/*
Package main (cmd/sync) - เครื่องมือ CLI สำหรับซิงก์ข้อมูลฟุตบอลจาก API-Football เข้าสู่ฐานข้อมูล PostgreSQL

ขั้นตอนและคำสั่งรันข้อมูลจริง (Real Sync / Migration Sequence):

1. ค้นหา ID ของลีกจาก API-Football (ค่าเริ่มต้น: Thailand):
go run ./cmd/sync leagues -country Thailand

2. ผูกลีกในฐานข้อมูลกับ External API ID (ทำครั้งแรกก่อนซิงก์ข้อมูลแมตช์):
go run ./cmd/sync link -name "Thai League 1" -id 296

3. ซิงก์ตารางแข่งขัน สถิติ และผลบอล (เลือกปีเดี่ยว หรือช่วงปี):
go run ./cmd/sync fixtures -season 2024
go run ./cmd/sync fixtures -season 2022-2026
go run ./cmd/sync fixtures -season 2024 -from 2024-08-01 -to 2025-05-31

4. ซิงก์รายชื่อนักเตะและโค้ชของทุกสโมสรลงฐานข้อมูล:
go run ./cmd/sync squads
*/
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"text/tabwriter"
	"time"
	_ "time/tzdata" // Timezone (Asia/Bangkok) ป้องกันปัญหาบน Alpine/Minimal Docker

	"football/internal/config"
	"football/internal/database"
	"football/internal/ingest"
	"football/internal/models"
	"football/internal/provider/apifootball"
)

const (
	dateFormat     = "2006-01-02"
	defaultCountry = "Thailand"
)

func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}

	// รองรับทั้ง Ctrl+C (SIGINT) และคำสั่ง Termination จาก Docker/K8s (SIGTERM)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if err := run(ctx, os.Args[1], os.Args[2:]); err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		os.Exit(1)
	}
}

func usage() {
	fmt.Fprintln(os.Stderr, `Usage: go run ./cmd/sync <command> [options]

Commands:
  leagues   [-country <name>]                                 ดูรายการลีกและ ID ของประเทศ (ค่าเริ่มต้น: Thailand)
  link      -name "<League Name>" -id <API_ID>                ผูกชื่อลีกในฐานข้อมูลกับ API ID
  fixtures  [-season <YYYY หรือ YYYY-YYYY>] [-from] [-to]      ซิงก์ตารางและผลการแข่งขัน
  squads                                                      ซิงก์ข้อมูลโค้ชและนักเตะของทุกทีม`)
}

func run(ctx context.Context, cmd string, args []string) error {
	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("load config: %w", err)
	}

	if cfg.APIFootballKey == "" && cmd != "link" {
		return errors.New("FOOTBALL_API_KEY is not set (โปรดระบุในไฟล์ .env)")
	}

	client := apifootball.New(cfg.APIFootballKey, apifootball.WithBaseURL(cfg.APIFootballBaseURL))

	switch cmd {
	case "leagues":
		return runLeagues(ctx, client, args)
	case "link":
		return runLink(cfg, args)
	case "fixtures":
		return runFixtures(ctx, cfg, client, args)
	case "squads":
		return runSquads(ctx, cfg, client)
	default:
		usage()
		return fmt.Errorf("unknown command %q", cmd)
	}
}

func runLeagues(ctx context.Context, c *apifootball.Client, args []string) error {
	fs := flag.NewFlagSet("leagues", flag.ContinueOnError)
	country := fs.String("country", defaultCountry, "ชื่อประเทศภาษาอังกฤษ")
	if err := fs.Parse(args); err != nil {
		return err
	}

	leagues, err := c.Leagues(ctx, *country)
	if err != nil {
		return fmt.Errorf("fetch leagues: %w", err)
	}

	tw := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
	fmt.Fprintln(tw, "ID\tTYPE\tCURRENT SEASON\tNAME")
	for _, l := range leagues {
		fmt.Fprintf(tw, "%s\t%s\t%d\t%s\n", l.ExternalID, l.Type, l.CurrentSeason, l.Name)
	}
	if err := tw.Flush(); err != nil {
		return err
	}

	printQuota(c)
	return nil
}

func runLink(cfg *config.Config, args []string) error {
	fs := flag.NewFlagSet("link", flag.ContinueOnError)
	name := fs.String("name", "", "ชื่อลีกในฐานข้อมูลของเรา (ต้องตรงทุกตัวอักษร)")
	id := fs.String("id", "", "league id ของ API-Football")
	if err := fs.Parse(args); err != nil {
		return err
	}

	if *name == "" || *id == "" {
		return errors.New("ต้องระบุทั้ง -name และ -id (เช่น -name \"Thai League 1\" -id 296)")
	}

	db, err := database.Connect(cfg.DatabaseURL)
	if err != nil {
		return fmt.Errorf("connect db: %w", err)
	}

	res := db.Model(&models.League{}).Where("name = ?", *name).Update("external_api_id", *id)
	if res.Error != nil {
		return fmt.Errorf("update league: %w", res.Error)
	}
	if res.RowsAffected == 0 {
		return fmt.Errorf("ไม่พบลีกชื่อ %q ในฐานข้อมูล", *name)
	}

	fmt.Printf("✓ ผูกลีก %q กับ API-Football ID %s สำเร็จเรียบร้อย\n", *name, *id)
	return nil
}

func runFixtures(ctx context.Context, cfg *config.Config, c *apifootball.Client, args []string) error {
	loc, err := time.LoadLocation(apifootball.DefaultTimezone)
	if err != nil {
		return fmt.Errorf("load timezone: %w", err)
	}

	fs := flag.NewFlagSet("fixtures", flag.ContinueOnError)
	fromS := fs.String("from", "", "วันเริ่มต้น YYYY-MM-DD (ไม่ระบุ = ทั้งฤดูกาล)")
	toS := fs.String("to", "", "วันสิ้นสุด YYYY-MM-DD (ไม่ระบุ = ทั้งฤดูกาล)")
	seasonS := fs.String("season", "", "ปีฤดูกาล เช่น 2024 หรือช่วงปี 2022-2026")
	if err := fs.Parse(args); err != nil {
		return err
	}

	seasons, err := parseSeasons(*seasonS, cfg.Season)
	if err != nil {
		return err
	}

	var from, to time.Time
	if *fromS != "" {
		from, err = time.ParseInLocation(dateFormat, *fromS, loc)
		if err != nil {
			return fmt.Errorf("invalid -from date: %w", err)
		}
	}
	if *toS != "" {
		to, err = time.ParseInLocation(dateFormat, *toS, loc)
		if err != nil {
			return fmt.Errorf("invalid -to date: %w", err)
		}
	}

	db, err := database.Connect(cfg.DatabaseURL)
	if err != nil {
		return fmt.Errorf("connect db: %w", err)
	}

	svc := ingest.New(db, c, slog.Default())

	var (
		totalRes   ingest.Result
		syncErrors []error
	)

	for _, season := range seasons {
		fmt.Printf("===> กำลังซิงก์ข้อมูลฤดูกาล %d...\n", season)

		res, err := svc.SyncFixtures(ctx, season, from, to)
		if err != nil {
			syncErrors = append(syncErrors, fmt.Errorf("season %d: %w", season, err))
		}

		totalRes.Leagues += res.Leagues
		totalRes.TeamsCreated += res.TeamsCreated
		totalRes.MatchesCreated += res.MatchesCreated
		totalRes.MatchesUpdated += res.MatchesUpdated
		totalRes.Skipped += res.Skipped

		fmt.Printf("   [ฤดูกาล %d] ลีก %d | ทีมใหม่ %d | แมตช์ใหม่ %d | แมตช์ที่อัปเดต %d | ข้าม %d\n",
			season, res.Leagues, res.TeamsCreated, res.MatchesCreated, res.MatchesUpdated, res.Skipped)
	}

	fmt.Printf("\nสรุปผลรวมทั้งหมด: ทีมใหม่ %d | แมตช์ใหม่ %d | แมตช์ที่อัปเดต %d | ข้าม %d\n",
		totalRes.TeamsCreated, totalRes.MatchesCreated, totalRes.MatchesUpdated, totalRes.Skipped)
	printQuota(c)

	return errors.Join(syncErrors...)
}

func runSquads(ctx context.Context, cfg *config.Config, c *apifootball.Client) error {
	db, err := database.Connect(cfg.DatabaseURL)
	if err != nil {
		return fmt.Errorf("connect db: %w", err)
	}

	svc := ingest.New(db, c, slog.Default())

	fmt.Println("===> กำลังซิงก์ข้อมูลโค้ชและรายชื่อนักเตะจาก API-Football...")
	res, err := svc.SyncSquadsAndCoaches(ctx)
	if err != nil {
		fmt.Printf("warning: %v\n", err)
	}

	fmt.Printf("\nสรุปผล: ตรวจสอบ %d ทีม | บันทึกโค้ชใหม่ %d คน | บันทึกนักเตะใหม่ %d คน\n",
		res.TeamsCount, res.CoachesCount, res.PlayersCount)
	printQuota(c)
	return err
}

func parseSeasons(s string, defaultSeason int) ([]int, error) {
	if s == "" {
		if defaultSeason != 0 {
			return []int{defaultSeason}, nil
		}
		return nil, errors.New("ต้องระบุ -season (เช่น -season 2024 หรือ 2022-2026) หรือตั้ง FOOTBALL_SEASON ใน .env")
	}

	// รองรับรูปแบบช่วงปี เช่น "2022-2026"
	if strings.Contains(s, "-") {
		parts := strings.Split(s, "-")
		if len(parts) != 2 {
			return nil, fmt.Errorf("invalid season range %q (expected format YYYY-YYYY)", s)
		}
		start, err1 := strconv.Atoi(strings.TrimSpace(parts[0]))
		end, err2 := strconv.Atoi(strings.TrimSpace(parts[1]))
		if err1 != nil || err2 != nil || start > end {
			return nil, fmt.Errorf("invalid season range %q (start year must be <= end year)", s)
		}
		out := make([]int, 0, end-start+1)
		for yr := start; yr <= end; yr++ {
			out = append(out, yr)
		}
		return out, nil
	}

	// รองรับรูปแบบจุลภาค เช่น "2022,2023,2024" หรือปีเดี่ยว "2024"
	parts := strings.Split(s, ",")
	out := make([]int, 0, len(parts))
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		yr, err := strconv.Atoi(p)
		if err != nil {
			return nil, fmt.Errorf("invalid season year %q: %w", p, err)
		}
		out = append(out, yr)
	}

	if len(out) == 0 {
		return nil, errors.New("ไม่พบปีฤดูกาลที่ถูกต้อง")
	}
	return out, nil
}

func printQuota(c *apifootball.Client) {
	if day, min := c.Quota(); day >= 0 || min >= 0 {
		fmt.Printf("โควตาคงเหลือ: รายวัน %d | รายนาที %d (-1 = ไม่จำกัด/ไม่ทราบ)\n", day, min)
	}
}
