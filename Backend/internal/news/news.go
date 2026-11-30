package news

import (
	"context"
	"encoding/json"
	"fmt"
	"html"
	"log/slog"
	"net/http"
	"strings"
	"time"
	"unicode"

	"football/internal/models"
)

const (
	ballthaiURL = "https://www.ballthai.com/wp-json/wp/v2/posts?_embed&per_page=%d"
	maxSubtitle = 160
)

var (
	httpClient = &http.Client{Timeout: 6 * time.Second}

	defaultBannerImages = []string{
		"https://images.unsplash.com/photo-1518091043644-c1d4457512c6?auto=format&fit=crop&w=1200&q=80",
		"https://images.unsplash.com/photo-1522778119026-d647f0596c20?auto=format&fit=crop&w=1200&q=80",
	}
)

type wpRenderedText struct {
	Rendered string `json:"rendered"`
}

type wpMedia struct {
	SourceURL string `json:"source_url"`
}

type wpTerm struct {
	Name string `json:"name"`
}

type wpEmbedded struct {
	FeaturedMedia []wpMedia  `json:"wp:featuredmedia"`
	Terms         [][]wpTerm `json:"wp:term"`
}

type ballthaiPost struct {
	ID       int            `json:"id"`
	Date     string         `json:"date"`
	Link     string         `json:"link"`
	Title    wpRenderedText `json:"title"`
	Excerpt  wpRenderedText `json:"excerpt"`
	Content  wpRenderedText `json:"content"`
	Embedded wpEmbedded     `json:"_embedded"`
}

// FetchFootballHeroes ดึงข่าวฟุตบอลจริงสดๆ จากสำนักข่าวฟุตบอลไทย Ballthai API
func FetchFootballHeroes(ctx context.Context, limit int) []models.HeroHighlight {
	if limit <= 0 {
		limit = 10
	} else if limit > 20 {
		limit = 20
	}

	heroes, err := fetchBallthaiNews(ctx, limit)
	if err != nil {
		slog.Warn("failed to fetch live news, fallback to default", "err", err)
		return DefaultHeroes()
	}
	if len(heroes) == 0 {
		return DefaultHeroes()
	}

	return heroes
}

// fetchBallthaiNews ดึงข่าวสารฟุตบอลไทยสดๆ จาก Ballthai REST API
func fetchBallthaiNews(ctx context.Context, limit int) ([]models.HeroHighlight, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, fmt.Sprintf(ballthaiURL, limit), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7)")
	req.Header.Set("Accept", "application/json")

	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("ballthai api returned status: %d", resp.StatusCode)
	}

	var posts []ballthaiPost
	if err := json.NewDecoder(resp.Body).Decode(&posts); err != nil {
		return nil, err
	}

	heroes := make([]models.HeroHighlight, 0, min(len(posts), limit))
	for i, p := range posts {
		title := cleanHTML(p.Title.Rendered)
		if title == "" {
			continue
		}

		imageURL := defaultBanner(i)
		if len(p.Embedded.FeaturedMedia) > 0 && p.Embedded.FeaturedMedia[0].SourceURL != "" {
			imageURL = p.Embedded.FeaturedMedia[0].SourceURL
		}

		tag := "ข่าวฟุตบอล"
		if len(p.Embedded.Terms) > 0 && len(p.Embedded.Terms[0]) > 0 && p.Embedded.Terms[0][0].Name != "" {
			tag = cleanHTML(p.Embedded.Terms[0][0].Name)
		}

		link := p.Link
		if link == "" {
			link = "/matches"
		}

		heroes = append(heroes, models.HeroHighlight{
			ID:          fmt.Sprintf("hero-%d", p.ID),
			Title:       title,
			Subtitle:    extractSubtitle(p.Content.Rendered, p.Excerpt.Rendered),
			ImageURL:    imageURL,
			Tag:         tag,
			RedirectURL: link,
		})

		if len(heroes) >= limit {
			break
		}
	}

	return heroes, nil
}

// DefaultHeroes รายการไฮไลท์สำรองกรณีฉุกเฉิน
func DefaultHeroes() []models.HeroHighlight {
	return []models.HeroHighlight{
		{
			ID:          "hero-1",
			Title:       "เกาะติดศึกการแข่งขันฟุตบอลไทยและผลบอลสดประจำสัปดาห์",
			Subtitle:    "ติดตามตารางคะแนน ผลบอลสด และสถิติการแข่งขันไทยลีกครบทุกสโมสร",
			ImageURL:    defaultBanner(0),
			Tag:         "ไทยลีก",
			RedirectURL: "/matches",
		},
		{
			ID:          "hero-2",
			Title:       "สรุปตารางคะแนนล่าสุด เช็คอันดับจ่าฝูงและโซนตกชั้น",
			Subtitle:    "คำนวณแต้มและผลต่างประตูได้เสียอย่างแม่นยำด้วยระบบวิเคราะห์ข้อมูล",
			ImageURL:    defaultBanner(1),
			Tag:         "ตารางคะแนน",
			RedirectURL: "/standings",
		},
	}
}

func defaultBanner(index int) string {
	if len(defaultBannerImages) == 0 {
		return ""
	}
	if index < 0 {
		index = 0
	}
	return defaultBannerImages[index%len(defaultBannerImages)]
}

func extractSubtitle(contentHTML, excerptHTML string) string {
	text := cleanHTML(contentHTML)
	if text == "" {
		text = cleanHTML(excerptHTML)
	}
	if text == "" {
		return "ติดตามความเคลื่อนไหวและรายละเอียดการแข่งขันฟุตบอลล่าสุดได้ที่นี่"
	}

	runes := []rune(text)
	if len(runes) > maxSubtitle {
		return string(runes[:maxSubtitle]) + "..."
	}
	return text
}

// cleanHTML ถอด HTML Tags, แปลง HTML Entities และจัดระเบียบช่องว่างแบบ Single-Pass Zero Allocation
func cleanHTML(s string) string {
	if s == "" {
		return ""
	}
	s = html.UnescapeString(s)

	var b strings.Builder
	b.Grow(len(s))

	inTag := false
	inSpace := true // เริ่มต้นเป็น true เพื่อตัด leading space อัตโนมัติ

	for _, r := range s {
		switch {
		case r == '<':
			inTag = true
		case r == '>':
			inTag = false
		case !inTag:
			if unicode.IsSpace(r) {
				if !inSpace {
					b.WriteByte(' ')
					inSpace = true
				}
			} else {
				b.WriteRune(r)
				inSpace = false
			}
		}
	}

	res := strings.TrimRight(b.String(), " ")
	// กำจัดเศษ HTML entity ที่ถูก WordPress ตัดขาด เช่น &#.. หรือ &#038;#..
	if idx := strings.Index(res, "&#"); idx != -1 {
		res = strings.TrimRight(res[:idx], " ")
	}
	return res
}
