// Package surgelog 解析 Surge 官方 Beta 频道数据，供 ops 留档与通知使用。
//
// 数据来源：Telegram 官方频道 @SurgeTestFlightFeed（英文原文）。
// 增量范围由留档中的 last-seen 标记决定。
package surgelog

import (
	"regexp"
	"strconv"
	"strings"
)

// BetaPost 是 Telegram @SurgeTestFlightFeed 的一条 TestFlight 更新说明。
// 保留官方英文原文：beta 多为协议/引擎细节（grpc-status、ECN、DERP 等），机器翻译易失真。
// BetaSection 是一条消息内部的一个平台段（官方常在一条消息里分端列改动）。
type BetaSection struct {
	Platform string   `json:"platform"` // Engine / Mac / iOS / tvOS
	Items    []string `json:"items"`
}

type BetaPost struct {
	ID       string `json:"id"`       // 形如 SurgeTestFlightFeed/460
	Date     string `json:"date"`     // 2026-11-16
	Platform string `json:"platform"` // 单段时的平台；多段时为「多端」
	Title    string `json:"title"`    // 首行标题
	// Sections 保留官方的分端结构；只有一段或没有段头时为空，改用 Items。
	Sections []BetaSection `json:"sections,omitempty"`
	Items    []string      `json:"items,omitempty"`
}

var (
	// Beta 标题里的平台关键字
	betaPlatformRe = regexp.MustCompile(`(?i)\b(iOS|tvOS|macOS|Mac|Engine)\b`)
	// 消息体里作为分组小标题出现的纯平台名（如「Surge Mac」独占一行）
	betaSectionRe = regexp.MustCompile(`(?i)^surge\s+(engine|mac|ios|tvos)$`)
	htmlTagRe     = regexp.MustCompile(`<[^>]+>`)
)

var htmlEscaper = strings.NewReplacer(
	"&amp;", "&", "&lt;", "<", "&gt;", ">", "&quot;", `"`, "&#39;", "'", "&nbsp;", " ",
)

// 数字实体（&#036; → $、&#33; → !）常见于 TG 的 HTML 里，必须先解码，
// 否则会出现「&#036;httpClient」「#&#33;include」这种残缺文本。
var numEntityRe = regexp.MustCompile(`&#(x?)([0-9A-Fa-f]+);`)

func unescapeHTML(s string) string {
	s = htmlEscaper.Replace(s)
	return numEntityRe.ReplaceAllStringFunc(s, func(m string) string {
		sub := numEntityRe.FindStringSubmatch(m)
		base := 10
		if sub[1] == "x" {
			base = 16
		}
		v, err := strconv.ParseInt(sub[2], base, 32)
		if err != nil {
			return m
		}
		return string(rune(v))
	})
}

// ParseTelegramFeed 解析 t.me/s/<channel> 的服务端渲染页面，提取最近若干条更新说明。
// Go 的 regexp 不支持 lookahead(?=)，故先按消息容器切分再逐块解析。
func ParseTelegramFeed(htmlText string, limit int) []BetaPost {
	postRe := regexp.MustCompile(`data-post="([^"]+)"`)
	dateRe := regexp.MustCompile(`datetime="([^"]+)"`)
	// 必须精确匹配正文的 js-message_text：宽匹配会把上面的
	// class="tgme_widget_message_text js-message_reply_text"（引用摘要）当成正文。
	textRe := regexp.MustCompile(`(?s)<div class="tgme_widget_message_text js-message_text"[^>]*>(.*?)</div>`)

	var out []BetaPost
	for chunk := range strings.SplitSeq(htmlText, `class="tgme_widget_message `) {
		pm := postRe.FindStringSubmatch(chunk)
		tm := textRe.FindStringSubmatch(chunk)
		if pm == nil || tm == nil {
			continue
		}
		raw := tm[1]
		raw = strings.NewReplacer("<br/>", "\n", "<br />", "\n", "<br>", "\n").Replace(raw)
		raw = unescapeHTML(htmlTagRe.ReplaceAllString(raw, ""))

		lines := make([]string, 0, 8)
		for ln := range strings.SplitSeq(raw, "\n") {
			if v := strings.TrimSpace(ln); v != "" {
				lines = append(lines, v)
			}
		}
		if len(lines) == 0 {
			continue
		}
		p := BetaPost{ID: pm[1], Title: lines[0], Platform: detectBetaPlatform(lines[0])}
		if d := dateRe.FindStringSubmatch(chunk); d != nil && len(d[1]) >= 10 {
			p.Date = d[1][:10]
		}
		// 官方常在一条消息里按端分段（Surge Engine / Surge Mac / Surge iOS / Surge tvOS）。
		// 独占一行的这些平台名是段头，不是条目，必须还原成结构而不是压平成前缀。
		var secs []BetaSection
		cur := BetaSection{}
		for _, ln := range lines[1:] {
			ln = strings.TrimSpace(strings.TrimPrefix(strings.TrimPrefix(ln, "•"), "-"))
			if ln == "" {
				continue
			}
			if m := betaSectionRe.FindStringSubmatch(ln); m != nil {
				if cur.Platform != "" || len(cur.Items) > 0 {
					secs = append(secs, cur)
				}
				cur = BetaSection{Platform: canonicalPlatform(m[1])}
				continue
			}
			cur.Items = append(cur.Items, ln)
		}
		if cur.Platform != "" || len(cur.Items) > 0 {
			secs = append(secs, cur)
		}

		// 只有一个段且无段头：保持扁平，避免给单端消息套多余层级
		switch {
		case len(secs) == 1 && secs[0].Platform == "":
			p.Items = secs[0].Items
		case len(secs) == 1:
			p.Platform = secs[0].Platform
			p.Items = secs[0].Items
		case len(secs) > 1:
			p.Sections = secs
			p.Platform = "多端"
		}
		out = append(out, p)
	}
	// 频道页面按时间正序，倒过来让最新在前
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out
}

// PostNumber 取消息编号（SurgeTestFlightFeed/429 → 429），解析失败返回 0。
func PostNumber(id string) int {
	_, after, ok := strings.CutLast(id, "/")
	if !ok {
		return 0
	}
	n := 0
	for _, c := range after {
		if c < '0' || c > '9' {
			return 0
		}
		n = n*10 + int(c-'0')
	}
	return n
}

// canonicalPlatform 把段头里的平台名规范成展示用名。
func canonicalPlatform(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "engine":
		return "Engine"
	case "mac", "macos":
		return "Mac"
	case "ios":
		return "iOS"
	case "tvos":
		return "tvOS"
	}
	return strings.TrimSpace(raw)
}

// detectBetaPlatform 从标题推断平台；取不到就标 Engine（「Beta Updates」多为引擎改动）。
func detectBetaPlatform(title string) string {
	m := betaPlatformRe.FindStringSubmatch(title)
	if m == nil {
		return "Engine"
	}
	switch strings.ToLower(m[1]) {
	case "ios":
		return "iOS"
	case "tvos":
		return "tvOS"
	case "macos", "mac":
		return "Mac"
	default:
		return "Engine"
	}
}
