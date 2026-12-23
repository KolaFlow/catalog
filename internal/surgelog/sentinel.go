package surgelog

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
)

// BetaArchiveSeed 是 docs/records/surge-beta.md 的初始骨架。
// last-seen 取历史上已收录的最后一条消息，避免首次建档时回灌历史。
func BetaArchiveSeed(lastSeen int) string {
	return fmt.Sprintf(`# Surge Beta 更新留档

> 由 .github/workflows/surge-beta.yml 每日自动维护；只追加官方频道
> [@SurgeTestFlightFeed](https://t.me/SurgeTestFlightFeed) 的原文，不修改模块规则。

<!-- surge-beta-last-seen: %d -->
`, lastSeen)
}

var betaLastSeenRe = regexp.MustCompile(`(?m)^<!-- surge-beta-last-seen: ([0-9]+) -->$`)

// ParseBetaLastSeen 读取增量留档中的最后已见消息编号。
func ParseBetaLastSeen(markdown string) (int, error) {
	match := betaLastSeenRe.FindStringSubmatch(markdown)
	if match == nil {
		return 0, fmt.Errorf("surge-beta.md 缺少 <!-- surge-beta-last-seen: N --> 状态行")
	}
	var lastSeen int
	if _, err := fmt.Sscanf(match[1], "%d", &lastSeen); err != nil || lastSeen <= 0 {
		return 0, fmt.Errorf("surge-beta.md 的 last-seen 编号无效：%q", match[1])
	}
	return lastSeen, nil
}

// NewBetaPosts 返回编号大于 lastSeen 的新消息，按编号升序并去重。
func NewBetaPosts(posts []BetaPost, lastSeen int) []BetaPost {
	seen := make(map[string]bool, len(posts))
	out := make([]BetaPost, 0, len(posts))
	for _, post := range posts {
		if PostNumber(post.ID) <= lastSeen || seen[post.ID] {
			continue
		}
		seen[post.ID] = true
		out = append(out, post)
	}
	sort.SliceStable(out, func(i, j int) bool {
		return PostNumber(out[i].ID) < PostNumber(out[j].ID)
	})
	return out
}

// AppendBetaArchive 把新消息追加到留档，并把 last-seen 推进到最大消息编号。
// 没有新消息时原样返回，调用方据此判断是否需要提交与通知。
func AppendBetaArchive(markdown string, posts []BetaPost) (string, int, int, error) {
	lastSeen, err := ParseBetaLastSeen(markdown)
	if err != nil {
		return "", 0, 0, err
	}
	fresh := NewBetaPosts(posts, lastSeen)
	if len(fresh) == 0 {
		return markdown, lastSeen, 0, nil
	}

	next := PostNumber(fresh[len(fresh)-1].ID)
	updated := betaLastSeenRe.ReplaceAllString(markdown,
		fmt.Sprintf("<!-- surge-beta-last-seen: %d -->", next))
	if !strings.HasSuffix(updated, "\n") {
		updated += "\n"
	}
	for _, post := range fresh {
		updated += "\n" + renderBetaArchivePost(post)
	}
	return updated, next, len(fresh), nil
}

func renderBetaArchivePost(post BetaPost) string {
	date := strings.TrimSpace(post.Date)
	if date == "" {
		date = "日期未知"
	}
	title := strings.TrimSpace(post.Title)
	if title == "" {
		title = "（无标题）"
	}

	var builder strings.Builder
	fmt.Fprintf(&builder, "## %s · %s\n\n", post.ID, date)
	fmt.Fprintf(&builder, "**%s**\n", title)
	if len(post.Sections) > 0 {
		for _, section := range post.Sections {
			fmt.Fprintf(&builder, "\n**%s**\n\n", section.Platform)
			writeBetaItems(&builder, section.Items)
		}
	} else {
		builder.WriteString("\n")
		writeBetaItems(&builder, post.Items)
	}
	return builder.String()
}

func writeBetaItems(builder *strings.Builder, items []string) {
	for _, item := range items {
		item = strings.TrimSpace(item)
		if item != "" {
			fmt.Fprintf(builder, "- %s\n", item)
		}
	}
}

// BetaDigestLines 生成 notify --message-file 使用的单行摘要。
func BetaDigestLines(posts []BetaPost) []string {
	lines := make([]string, 0, len(posts))
	for _, post := range posts {
		parts := []string{post.ID}
		if post.Date != "" {
			parts = append(parts, post.Date)
		}
		if post.Platform != "" {
			parts = append(parts, post.Platform)
		}
		if post.Title != "" {
			parts = append(parts, post.Title)
		}
		lines = append(lines, strings.Join(parts, " · "))
	}
	return lines
}
