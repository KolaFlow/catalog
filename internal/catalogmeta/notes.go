package catalogmeta

import (
	"path/filepath"
	"regexp"
	"strings"
)

const maxNoteBullets = 8

// ModuleNote stores structured, strictly non-fabricated page scopes and bullet
// points extracted directly from a module's original #!desc text.
type ModuleNote struct {
	Scopes  []string `json:"scopes,omitempty"`
	Bullets []string `json:"bullets,omitempty"`
}

// ModuleNotesDoc is written to catalog/dist/module-notes.json.
type ModuleNotesDoc struct {
	SchemaVersion int                   `json:"schemaVersion"`
	Count         int                   `json:"count"`
	Notes         map[string]ModuleNote `json:"notes"`
}

var (
	knownScopes = []string{
		"开屏", "弹窗", "首页", "信息流", "搜索", "消息",
		"购物车", "商详", "下单", "我的", "订单", "播放页",
		"评论", "发现", "频道", "个人主页", "设置", "启动",
	}
	bulletSplitRe = regexp.MustCompile(`[\r\n;；。]+`)
	actionPrefixes = []string{"移除", "去除", "精简", "屏蔽", "隐藏", "禁用", "阻断", "去广告", "支持"}
)

func splitBulletParts(clean string) []string {
	var parts []string
	for _, seg := range bulletSplitRe.Split(clean, -1) {
		seg = strings.TrimSpace(seg)
		if seg == "" {
			continue
		}
		// Split on whitespace immediately preceding a known action verb.
		tokens := strings.Fields(seg)
		cur := ""
		for _, tok := range tokens {
			startsAction := false
			for _, pfx := range actionPrefixes {
				if strings.HasPrefix(tok, pfx) {
					startsAction = true
					break
				}
			}
			if cur != "" && startsAction {
				parts = append(parts, cur)
				cur = tok
			} else if cur == "" {
				cur = tok
			} else {
				cur += " " + tok
			}
		}
		if cur != "" {
			parts = append(parts, cur)
		}
	}
	return parts
}

// ExtractModuleNote extracts page scopes and readable bullet points from desc.
// Returns false if desc is empty or produces no structured info.
func ExtractModuleNote(desc string) (ModuleNote, bool) {
	clean := strings.TrimSpace(desc)
	if clean == "" {
		return ModuleNote{}, false
	}

	var scopes []string
	for _, sc := range knownScopes {
		if strings.Contains(clean, sc) {
			scopes = append(scopes, sc)
		}
	}

	var bullets []string
	seen := make(map[string]bool)
	for _, part := range splitBulletParts(clean) {
		p := strings.TrimSpace(part)
		p = strings.TrimLeft(p, "-•·* ")
		if len([]rune(p)) < 4 || seen[p] {
			continue
		}
		seen[p] = true
		bullets = append(bullets, p)
		if len(bullets) >= maxNoteBullets {
			break
		}
	}

	if len(scopes) == 0 && len(bullets) <= 1 {
		return ModuleNote{}, false
	}
	return ModuleNote{Scopes: scopes, Bullets: bullets}, true
}

// BuildModuleNotes scans a catalog snapshot directory and writes module-notes.json.
func BuildModuleNotes(snapshotDir, outFile string) (int, error) {
	_, mods, err := loadModules(snapshotDir)
	if err != nil {
		return 0, err
	}
	notes := make(map[string]ModuleNote)
	for id, m := range mods {
		desc := strVal(m, "description")
		if note, ok := ExtractModuleNote(desc); ok {
			notes[id] = note
		}
	}
	if outFile == "" {
		outFile = filepath.Join(snapshotDir, "module-notes.json")
	}
	doc := ModuleNotesDoc{
		SchemaVersion: 1,
		Count:         len(notes),
		Notes:         notes,
	}
	if err := writeJSON(outFile, doc); err != nil {
		return 0, err
	}
	return len(notes), nil
}
