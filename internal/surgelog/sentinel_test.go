package surgelog

import (
	"strings"
	"testing"
)

func TestAppendBetaArchive(t *testing.T) {
	seed := BetaArchiveSeed(462)
	posts := []BetaPost{
		{
			ID:       "SurgeTestFlightFeed/464",
			Date:     "2026-11-22",
			Platform: "多端",
			Title:    "Surge 6.13.0",
			Sections: []BetaSection{
				{Platform: "Mac", Items: []string{"新增 A"}},
				{Platform: "iOS", Items: []string{"修复 B"}},
			},
		},
		{
			ID:       "SurgeTestFlightFeed/463",
			Date:     "2026-11-21",
			Platform: "Engine",
			Title:    "Beta Updates",
			Items:    []string{"修复 C"},
		},
		{
			ID:    "SurgeTestFlightFeed/462",
			Title: "已见消息",
		},
	}

	got, lastSeen, added, err := AppendBetaArchive(seed, posts)
	if err != nil {
		t.Fatal(err)
	}
	if lastSeen != 464 || added != 2 {
		t.Fatalf("lastSeen=%d added=%d, want 464/2", lastSeen, added)
	}
	if !strings.Contains(got, "<!-- surge-beta-last-seen: 464 -->") {
		t.Fatal("未推进 last-seen")
	}
	if strings.Contains(got, "已见消息") {
		t.Fatal("已见消息不应重复追加")
	}
	if strings.Index(got, "SurgeTestFlightFeed/463") > strings.Index(got, "SurgeTestFlightFeed/464") {
		t.Fatal("新消息应按编号升序追加")
	}
	for _, want := range []string{"**Mac**", "- 新增 A", "**iOS**", "- 修复 B", "- 修复 C"} {
		if !strings.Contains(got, want) {
			t.Errorf("留档缺少 %q", want)
		}
	}
}

func TestAppendBetaArchiveNoChange(t *testing.T) {
	seed := BetaArchiveSeed(462)
	got, lastSeen, added, err := AppendBetaArchive(seed, []BetaPost{{ID: "SurgeTestFlightFeed/462"}})
	if err != nil {
		t.Fatal(err)
	}
	if got != seed || lastSeen != 462 || added != 0 {
		t.Fatalf("无新消息时应原样返回，gotChanged=%v lastSeen=%d added=%d", got != seed, lastSeen, added)
	}
}

func TestParseBetaLastSeenRejectsMissingMarker(t *testing.T) {
	if _, err := ParseBetaLastSeen("# 无状态\n"); err == nil {
		t.Fatal("缺少状态行时应报错")
	}
}

func TestBetaDigestLines(t *testing.T) {
	got := BetaDigestLines([]BetaPost{
		{ID: "SurgeTestFlightFeed/463", Date: "2026-11-21", Platform: "Engine", Title: "Beta Updates"},
	})
	want := "SurgeTestFlightFeed/463 · 2026-11-21 · Engine · Beta Updates"
	if len(got) != 1 || got[0] != want {
		t.Fatalf("BetaDigestLines() = %#v, want %#v", got, []string{want})
	}
}

func TestParseTelegramFeedAndAppend(t *testing.T) {
	html := `<div class="tgme_widget_message " data-post="SurgeTestFlightFeed/463">
<time datetime="2026-11-21T10:00:00+00:00"></time>
<div class="tgme_widget_message_text js-message_text">Surge Mac 6.13.0<br/>Improvements<br/>• Faster rule matching.</div>
</div>`
	posts := ParseTelegramFeed(html, 0)
	got, lastSeen, added, err := AppendBetaArchive(BetaArchiveSeed(462), posts)
	if err != nil {
		t.Fatal(err)
	}
	if lastSeen != 463 || added != 1 {
		t.Fatalf("lastSeen=%d added=%d, want 463/1", lastSeen, added)
	}
	for _, want := range []string{"SurgeTestFlightFeed/463", "**Surge Mac 6.13.0**", "- Faster rule matching."} {
		if !strings.Contains(got, want) {
			t.Errorf("留档缺少 %q", want)
		}
	}
}
