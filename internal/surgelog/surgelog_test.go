package surgelog

import "testing"

func TestPostNumber(t *testing.T) {
	cases := []struct {
		id   string
		want int
	}{
		{"SurgeTestFlightFeed/429", 429},
		{"a/b/10086", 10086},
		{"SurgeTestFlightFeed", 0},
		{"SurgeTestFlightFeed/42x", 0},
		{"SurgeTestFlightFeed/", 0},
		{"/7", 7},
		{"", 0},
	}
	for _, c := range cases {
		if got := PostNumber(c.id); got != c.want {
			t.Errorf("PostNumber(%q) = %d，期望 %d", c.id, got, c.want)
		}
	}
}

func TestParseTelegramFeedSections(t *testing.T) {
	html := `<div class="tgme_widget_message " data-post="SurgeTestFlightFeed/468">
<time datetime="2026-11-27T10:00:00+00:00"></time>
<div class="tgme_widget_message_text js-message_text">Surge 6.14.0 Beta<br/>Surge Mac<br/>• Faster rule matching.<br/>Surge iOS<br/>• Fixed ECN.</div>
</div>`
	posts := ParseTelegramFeed(html, 0)
	if len(posts) != 1 {
		t.Fatalf("解析条数 = %d，期望 1", len(posts))
	}
	p := posts[0]
	if p.ID != "SurgeTestFlightFeed/468" || p.Date != "2026-11-27" || p.Platform != "多端" {
		t.Fatalf("消息元数据不对：%+v", p)
	}
	if len(p.Sections) != 2 || p.Sections[0].Platform != "Mac" || p.Sections[1].Platform != "iOS" {
		t.Fatalf("分端结构不对：%+v", p.Sections)
	}
}
