package main

import (
	"errors"
	"log"

	c "football/internal/config"
	db "football/internal/database"
	h "football/internal/handlers"
	mid "football/internal/middleware"
	rc "football/internal/redis"
	s "football/internal/storage"

	"github.com/gofiber/fiber/v3"
	"github.com/gofiber/fiber/v3/middleware/cors"
	"github.com/gofiber/fiber/v3/middleware/logger"
	"github.com/gofiber/fiber/v3/middleware/recover"
	"gorm.io/gorm"
)

func main() {
	cfg, err := c.Load()
	if err != nil {
		log.Fatalf("config: %v", err)
	}

	db, err := db.Connect(cfg.DatabaseURL)
	if err != nil {
		log.Fatalf("connect database: %v", err)
	}
	log.Println("database connected")

	// start redis
	rCache := rc.New(cfg.RedisURL)

	app := fiber.New(fiber.Config{
		ErrorHandler: jsonErrorHandler,
	})

	app.Use(recover.New())
	app.Use(logger.New())
	app.Use(cors.New())

	registerRoutes(app, db, cfg, rCache)

	log.Fatal(app.Listen(":" + cfg.Port))
}

func registerRoutes(app *fiber.App, db *gorm.DB, cfg *c.Config, rCache *rc.Cache) {
	api := app.Group("/api/v1")

	// Health check
	api.Get("/health", func(c fiber.Ctx) error {
		sqlDB, err := db.DB()
		if err != nil || sqlDB.Ping() != nil {
			return fiber.NewError(fiber.StatusServiceUnavailable, "database unavailable")
		}
		return c.JSON(fiber.Map{"status": "ok"})
	})

	// Seasons
	matches := h.NewMatchHandler(db)
	api.Get("/seasons", matches.Seasons)

	// Leagues
	leagues := h.NewLeagueHandler(db)
	lg := api.Group("/leagues")
	lg.Get("/", leagues.List)
	lg.Get("/:id", leagues.Get)

	// Teams
	teams := h.NewTeamHandler(db)
	tg := api.Group("/teams")
	tg.Get("/", teams.List)
	tg.Get("/:id", teams.Get)

	// Matches
	mg := api.Group("/matches")
	mg.Get("/", matches.List)
	mg.Get("/:id", matches.Get)

	// Sync
	sync := h.NewSyncHandler(db, cfg, rCache)
	api.Post("/sync/fixtures", sync.SyncFixtures)
	api.Post("/sync/squads", sync.SyncSquads)

	// Standings (ตารางคะแนน)
	standings := h.NewStandingsHandler(db, rCache)
	api.Get("/standings", standings.Get)

	// Object Storage (MinIO / AWS S3)
	store, err := s.New(s.Config{
		Endpoint:  cfg.MinioEndpoint,
		AccessKey: cfg.MinioAccessKey,
		SecretKey: cfg.MinioSecretKey,
		UseSSL:    cfg.MinioUseSSL,
		Bucket:    cfg.MinioBucket,
		PublicURL: cfg.MinioPublicURL,
	})
	if err != nil {
		log.Printf("warning: storage init: %v", err)
	}

	// User & Profile
	users := h.NewUserHandler(db, cfg, store)
	protected := mid.Protected(cfg.JWTSecret)
	optAuth := mid.OptionalAuth(cfg.JWTSecret)

	api.Post("/register", users.Register)
	api.Post("/login", users.Login)
	api.Get("/profile", protected, users.Profile)
	api.Put("/profile", protected, users.UpdateProfile)
	api.Post("/profile/avatar", protected, users.UploadAvatar)

	// Favorites
	favorites := h.NewFavoriteHandler(db)
	fav := api.Group("/favorites", optAuth)
	fav.Get("/", favorites.List)
	fav.Post("/:team_id", favorites.Add)
	fav.Delete("/:team_id", favorites.Remove)

	// Extra Features (News, Form, Coach, Squad, Lineups, Venue)
	extra := h.NewExtraHandler(db, rCache)
	api.Get("/news", extra.News)
	api.Get("/heroes", extra.News)
	api.Get("/teams/:id/form", extra.TeamForm)
	api.Get("/teams/:id/coach", extra.TeamCoach)
	api.Get("/teams/:id/squad", extra.TeamSquad)
	api.Get("/matches/:id/lineups", extra.MatchLineups)
	api.Get("/matches/:id/venue", extra.MatchVenue)
}

func jsonErrorHandler(c fiber.Ctx, err error) error {
	code := fiber.StatusInternalServerError
	msg := "internal server error"

	var fe *fiber.Error
	if errors.As(err, &fe) {
		code = fe.Code
		msg = fe.Message
	} else {
		log.Printf("unhandled error: %v", err)
	}

	return c.Status(code).JSON(fiber.Map{"error": msg})
}
