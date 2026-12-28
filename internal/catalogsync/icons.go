package catalogsync

import (
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// trustedIconHosts lists the only hosts allowed to serve remote module icons.
// Keep in sync with miniapp catalog-core.js TRUSTED_ICON_HOSTS and
// miniapp-server scripts/catalog/data_candidate.py TRUSTED_ICON_HOSTS.
var trustedIconHosts = map[string]bool{
	"raw.githubusercontent.com":     true,
	"is1-ssl.mzstatic.com":          true,
	"avatars.githubusercontent.com": true,
	"cdn.jsdelivr.net":              true,
	"fastly.jsdelivr.net":           true,
	"gcore.jsdelivr.net":            true,
}

// allowedIconIDs mirrors the Tabler symbols shipped in miniapp tabler-icons.svg.
var allowedIconIDs = map[string]bool{
	"shield-lock": true, "sparkles": true, "key": true, "lock": true, "player-play": true,
	"device-tv": true, "code": true, "plug": true, "brand-apple": true, "message-circle": true,
	"book": true, "world": true, "arrows-sort": true, "wifi": true, "activity": true,
	"server": true, "chart-bar": true, "database": true, "wallet": true, "credit-card": true,
	"brand-telegram": true, "brand-github": true, "brand-x": true, "device-mobile": true,
	"device-desktop": true, "cloud-download": true, "file-download": true, "settings": true,
	"package": true, "tag": true, "star": true,
}

var allowedIconTones = map[string]bool{
	"teal": true, "blue": true, "green": true, "amber": true, "plum": true,
}

var iconImageExtRe = regexp.MustCompile(`(?i)\.(?:png|jpe?g|webp|svg|ico|gif)$`)

// NormalizeTrustedIconURL validates a module icon URL against the trusted host
// allowlist and returns a canonical https URL, or "" when the URL is rejected.
// GitHub /raw/ URLs are rewritten to raw.githubusercontent.com to skip redirects.
func NormalizeTrustedIconURL(raw string) string {
	if raw == "" || raw != strings.TrimSpace(raw) {
		return ""
	}
	s := strings.Trim(raw, `"'`)
	if s == "" || s != strings.TrimSpace(s) || len(s) > 512 || !strings.HasPrefix(s, "https://") {
		return ""
	}
	for _, r := range s {
		if r < 0x20 || r == 0x7f || r == ' ' || r == '\\' || r == '\t' || r == '\n' || r == '\r' {
			return ""
		}
	}
	const githubPrefix = "https://github.com/"
	if strings.HasPrefix(s, githubPrefix) && !strings.ContainsAny(s, "?#") {
		parts := strings.SplitN(s[len(githubPrefix):], "/", 3)
		if len(parts) == 3 && parts[0] != "" && parts[1] != "" && strings.HasPrefix(parts[2], "raw/") {
			if tail := parts[2][len("raw/"):]; tail != "" {
				s = "https://raw.githubusercontent.com/" + parts[0] + "/" + parts[1] + "/" + tail
			}
		}
	}
	u, err := url.Parse(s)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || u.Hostname() == "" {
		return ""
	}
	if u.Port() != "" || u.Fragment != "" || strings.Contains(s, "#") {
		return ""
	}
	host := strings.ToLower(u.Hostname())
	if !trustedIconHosts[host] {
		return ""
	}
	if u.Path == "" || u.Path == "/" {
		return ""
	}
	decoded, err := url.PathUnescape(u.Path)
	if err != nil || strings.Contains(decoded, "\\") {
		return ""
	}
	segs := strings.Split(strings.Trim(decoded, "/"), "/")
	if len(segs) == 0 {
		return ""
	}
	for _, seg := range segs {
		if seg == "." || seg == ".." || seg == "" {
			return ""
		}
	}
	if host == "raw.githubusercontent.com" || strings.HasSuffix(host, ".jsdelivr.net") {
		if !iconImageExtRe.MatchString(decoded) {
			return ""
		}
	}
	if host == "raw.githubusercontent.com" && len(segs) < 4 {
		// raw.githubusercontent.com/<owner>/<repo>/<ref>/<path>
		return ""
	}
	out := u.String()
	if len(out) > 512 {
		return ""
	}
	return out
}

// IconOverride is one module-icons.json entry or one icon-overrides.json
// module override. Fields are optional; omitted fields fall back to lower layers.
type IconOverride struct {
	URL  string `json:"u,omitempty"`
	Icon string `json:"i,omitempty"`
	Tone string `json:"t,omitempty"`
}

// IconRule matches a module by keywords (case-insensitive substring, any match)
// and/or regex, then contributes an icon URL and/or semantic icon + tone.
type IconRule struct {
	Match []string `json:"match,omitempty"`
	Regex string   `json:"regex,omitempty"`
	URL   string   `json:"u,omitempty"`
	Icon  string   `json:"i,omitempty"`
	Tone  string   `json:"t,omitempty"`

	compiled *regexp.Regexp
}

func (r *IconRule) matches(text string) bool {
	if r.compiled != nil && r.compiled.MatchString(text) {
		return true
	}
	for _, keyword := range r.Match {
		keyword = strings.ToLower(strings.TrimSpace(keyword))
		if keyword != "" && strings.Contains(text, keyword) {
			return true
		}
	}
	return false
}

// IconOverridesDoc is the offline authored catalog/icon-overrides.json contract.
type IconOverridesDoc struct {
	SchemaVersion int                     `json:"schemaVersion"`
	AppRules      []IconRule              `json:"appRules,omitempty"`
	SemanticRules []IconRule              `json:"semanticRules,omitempty"`
	Modules       map[string]IconOverride `json:"modules,omitempty"`
}

// ModuleIconsDoc is the generated catalog/dist/module-icons.json contract.
type ModuleIconsDoc struct {
	SchemaVersion int                  `json:"schemaVersion"`
	Count         int                  `json:"count"`
	HeaderCount   int                  `json:"headerCount"`
	OverrideCount int                  `json:"overrideCount"`
	Icons         map[string]IconEntry `json:"icons"`
}

// IconEntry is one module's resolved icon. Icon and Tone are always present;
// URL is present only when a trusted remote icon (native #!icon= or override) exists.
type IconEntry struct {
	URL  string `json:"u,omitempty"`
	Icon string `json:"i"`
	Tone string `json:"t"`
}

// ModuleIconsStats summarizes icon coverage for command output and tests.
type ModuleIconsStats struct {
	Total         int `json:"total"`
	HeaderIcons   int `json:"headerIcons"`
	OverrideIcons int `json:"overrideIcons"`
	RemoteIcons   int `json:"remoteIcons"`
	SemanticOnly  int `json:"semanticOnly"`
}

func normalizeIconOverride(entry IconOverride) (IconOverride, error) {
	out := IconOverride{}
	if entry.URL != "" {
		u := NormalizeTrustedIconURL(entry.URL)
		if u == "" {
			return out, fmt.Errorf("untrusted icon url %q", entry.URL)
		}
		out.URL = u
	}
	if entry.Icon != "" {
		if !allowedIconIDs[entry.Icon] {
			return out, fmt.Errorf("unknown icon id %q", entry.Icon)
		}
		out.Icon = entry.Icon
	}
	if entry.Tone != "" {
		if !allowedIconTones[entry.Tone] {
			return out, fmt.Errorf("unknown icon tone %q", entry.Tone)
		}
		out.Tone = entry.Tone
	}
	return out, nil
}

func normalizeIconRule(rule *IconRule, semantic bool) error {
	if len(rule.Match) == 0 && rule.Regex == "" {
		return fmt.Errorf("rule requires match or regex")
	}
	for _, keyword := range rule.Match {
		if strings.TrimSpace(keyword) == "" {
			return fmt.Errorf("empty match keyword")
		}
	}
	if rule.Regex != "" {
		compiled, err := regexp.Compile(rule.Regex)
		if err != nil {
			return fmt.Errorf("invalid regex %q: %w", rule.Regex, err)
		}
		rule.compiled = compiled
	}
	norm, err := normalizeIconOverride(IconOverride{URL: rule.URL, Icon: rule.Icon, Tone: rule.Tone})
	if err != nil {
		return err
	}
	if norm.URL == "" && norm.Icon == "" && norm.Tone == "" {
		return fmt.Errorf("rule contributes no icon")
	}
	if semantic && (norm.Icon == "" || norm.Tone == "") {
		return fmt.Errorf("semantic rule requires i and t")
	}
	if semantic && norm.URL != "" {
		return fmt.Errorf("semantic rule must not carry u")
	}
	if norm.Icon != "" && norm.Tone == "" && !semantic {
		return fmt.Errorf("rule with i requires t")
	}
	rule.URL, rule.Icon, rule.Tone = norm.URL, norm.Icon, norm.Tone
	return nil
}

func loadIconOverrides(path string) (*IconOverridesDoc, error) {
	doc := &IconOverridesDoc{SchemaVersion: 1}
	if path == "" {
		return doc, nil
	}
	raw, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return doc, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(raw, doc); err != nil {
		return nil, fmt.Errorf("parse icon-overrides.json: %w", err)
	}
	if doc.SchemaVersion != 1 {
		return nil, fmt.Errorf("icon-overrides.json: expected schemaVersion 1")
	}
	for i := range doc.AppRules {
		if err := normalizeIconRule(&doc.AppRules[i], false); err != nil {
			return nil, fmt.Errorf("icon-overrides.json appRules[%d]: %w", i, err)
		}
	}
	for i := range doc.SemanticRules {
		if err := normalizeIconRule(&doc.SemanticRules[i], true); err != nil {
			return nil, fmt.Errorf("icon-overrides.json semanticRules[%d]: %w", i, err)
		}
	}
	for id, entry := range doc.Modules {
		norm, err := normalizeIconOverride(entry)
		if err != nil {
			return nil, fmt.Errorf("icon-overrides.json modules[%s]: %w", id, err)
		}
		doc.Modules[id] = norm
	}
	return doc, nil
}

type iconModule struct {
	ID           string
	Name         string
	CategoryID   string
	RawCategory  string
	Tags         []string
	Capabilities []string
}

func iconsString(value any) string {
	s, _ := value.(string)
	return s
}

func iconsStrings(value any) []string {
	raw, ok := value.([]any)
	if !ok {
		return nil
	}
	out := make([]string, 0, len(raw))
	for _, item := range raw {
		if s, ok := item.(string); ok {
			out = append(out, s)
		}
	}
	return out
}

func loadIconModules(snapshotDir string) ([]iconModule, error) {
	idx, err := VerifySnapshot(snapshotDir)
	if err != nil {
		return nil, err
	}
	var mods []iconModule
	for _, shardEntry := range idx.Shards {
		raw, err := os.ReadFile(filepath.Join(snapshotDir, shardEntry.File))
		if err != nil {
			return nil, err
		}
		var shard struct {
			Fields []string `json:"fields"`
			Rows   [][]any  `json:"rows"`
		}
		if err := json.Unmarshal(raw, &shard); err != nil {
			return nil, fmt.Errorf("parse shard %s: %w", shardEntry.File, err)
		}
		col := make(map[string]int, len(shard.Fields))
		for i, field := range shard.Fields {
			col[field] = i
		}
		get := func(row []any, field string) any {
			if i, ok := col[field]; ok && i < len(row) {
				return row[i]
			}
			return nil
		}
		for _, row := range shard.Rows {
			id := iconsString(get(row, "id"))
			if id == "" {
				continue
			}
			mods = append(mods, iconModule{
				ID:           id,
				Name:         iconsString(get(row, "name")),
				CategoryID:   iconsString(get(row, "categoryId")),
				RawCategory:  iconsString(get(row, "rawCategory")),
				Tags:         iconsStrings(get(row, "tags")),
				Capabilities: iconsStrings(get(row, "capabilities")),
			})
		}
	}
	sort.Slice(mods, func(i, j int) bool { return mods[i].ID < mods[j].ID })
	return mods, nil
}

func iconCategoryLabel(categoryID string) string {
	switch strings.ToLower(categoryID) {
	case "adblock":
		return "广告拦截"
	case "purify":
		return "界面净化"
	case "network":
		return "网络优化"
	case "privacy":
		return "隐私保护"
	case "enhance":
		return "功能增强"
	case "utility":
		return "工具辅助"
	}
	return ""
}

// defaultSemanticIcon mirrors miniapp catalog-core.js defaultSemanticIcon so
// every module always has a meaningful icon even without any override rule.
func defaultSemanticIcon(mod iconModule) (string, string) {
	catID := strings.ToLower(mod.CategoryID)
	cat := iconCategoryLabel(mod.CategoryID)
	scope := catID + " " + cat
	name := strings.ToLower(mod.Name)
	tags := make([]string, 0, len(mod.Tags))
	for _, tag := range mod.Tags {
		tags = append(tags, strings.ToLower(tag))
	}
	tagText := strings.Join(tags, " ")
	caps := make([]string, 0, len(mod.Capabilities))
	for _, capability := range mod.Capabilities {
		caps = append(caps, strings.ToLower(capability))
	}
	hasCap := func(want string) bool {
		for _, capability := range caps {
			if capability == want {
				return true
			}
		}
		return false
	}
	containsAny := func(haystack string, needles ...string) bool {
		for _, needle := range needles {
			if needle != "" && strings.Contains(haystack, needle) {
				return true
			}
		}
		return false
	}
	switch {
	case containsAny(scope, "adblock", "广告", "去广告"):
		return "shield-lock", "green"
	case containsAny(scope, "purify", "净化"):
		return "sparkles", "teal"
	case containsAny(scope, "解锁", "unlock"):
		return "key", "amber"
	case containsAny(scope, "流媒体", "stream"):
		return "player-play", "plum"
	case containsAny(scope, "apple", "苹果"):
		return "brand-apple", "blue"
	case containsAny(scope, "字幕", "翻译", "translat"):
		return "message-circle", "blue"
	case containsAny(scope, "privacy", "隐私"):
		return "lock", "teal"
	case containsAny(scope, "network", "网络优化", "规则分流"):
		return "world", "plum"
	case hasCap("panel") || containsAny(scope, "panel", "面板"):
		return "chart-bar", "blue"
	case hasCap("script") || containsAny(scope, "enhance", "功能增强"):
		return "code", "teal"
	case containsAny(name, "广告", "去广告", "adblock", "adguard") || containsAny(tagText, "广告", "adblock", "去广告"):
		return "shield-lock", "green"
	case containsAny(name, "解锁", "会员", "vip"):
		return "key", "amber"
	case containsAny(name, "面板", "panel"):
		return "chart-bar", "blue"
	case containsAny(name, "字幕", "翻译", "translat"):
		return "message-circle", "blue"
	case containsAny(name, "网络", "wifi", "dns", "代理"):
		return "wifi", "blue"
	case containsAny(name, "脚本", "script"):
		return "code", "teal"
	}
	return "package", "teal"
}

func resolveModuleIcon(mod iconModule, headerIcons map[string]string, doc *IconOverridesDoc, stats *ModuleIconsStats) IconEntry {
	override := doc.Modules[mod.ID]
	appText := strings.ToLower(mod.Name + " " + strings.Join(mod.Tags, " "))
	// Capabilities (MITM/Script/Panel/Rule) are generic across nearly every
	// module, so semantic rules match name, tags and category only.
	semanticText := strings.ToLower(strings.Join([]string{
		mod.Name, strings.Join(mod.Tags, " "), mod.RawCategory, mod.CategoryID,
	}, " "))

	entry := IconEntry{}
	fromHeader := false
	if u := NormalizeTrustedIconURL(headerIcons[mod.ID]); u != "" {
		entry.URL = u
		fromHeader = true
	} else if override.URL != "" {
		entry.URL = override.URL
	}

	var appRule *IconRule
	for i := range doc.AppRules {
		if doc.AppRules[i].matches(appText) {
			appRule = &doc.AppRules[i]
			break
		}
	}
	if entry.URL == "" && appRule != nil && appRule.URL != "" {
		entry.URL = appRule.URL
	}
	entry.Icon = override.Icon
	entry.Tone = override.Tone
	if appRule != nil {
		if entry.Icon == "" {
			entry.Icon = appRule.Icon
		}
		if entry.Tone == "" {
			entry.Tone = appRule.Tone
		}
	}
	if entry.Icon == "" || entry.Tone == "" {
		for i := range doc.SemanticRules {
			rule := &doc.SemanticRules[i]
			if !rule.matches(semanticText) {
				continue
			}
			if entry.Icon == "" {
				entry.Icon = rule.Icon
			}
			if entry.Tone == "" {
				entry.Tone = rule.Tone
			}
			break
		}
	}
	defIcon, defTone := defaultSemanticIcon(mod)
	if entry.Icon == "" {
		entry.Icon = defIcon
	}
	if entry.Tone == "" {
		entry.Tone = defTone
	}

	if fromHeader {
		stats.HeaderIcons++
	} else if entry.URL != "" {
		stats.OverrideIcons++
	}
	if entry.URL != "" {
		stats.RemoteIcons++
	} else {
		stats.SemanticOnly++
	}
	return entry
}

// BuildModuleIcons resolves one icon record per active module in snapshotDir and
// writes module-icons.json. Layer priority: native #!icon= from headerIconsPath,
// then exact module override, then ordered app/semantic rules, then the
// deterministic category fallback. Every module always receives icon i and tone t.
func BuildModuleIcons(snapshotDir, headerIconsPath, overridesPath, outPath string) (ModuleIconsStats, error) {
	var stats ModuleIconsStats
	mods, err := loadIconModules(snapshotDir)
	if err != nil {
		return stats, err
	}
	headerIcons := map[string]string{}
	if headerIconsPath != "" {
		raw, err := os.ReadFile(headerIconsPath)
		if err == nil {
			if err := json.Unmarshal(raw, &headerIcons); err != nil {
				return stats, fmt.Errorf("parse header icons: %w", err)
			}
		} else if !os.IsNotExist(err) {
			return stats, err
		}
	}
	doc, err := loadIconOverrides(overridesPath)
	if err != nil {
		return stats, err
	}
	icons := make(map[string]IconEntry, len(mods))
	for _, mod := range mods {
		icons[mod.ID] = resolveModuleIcon(mod, headerIcons, doc, &stats)
	}
	stats.Total = len(icons)
	out := ModuleIconsDoc{
		SchemaVersion: 1,
		Count:         len(icons),
		HeaderCount:   stats.HeaderIcons,
		OverrideCount: stats.OverrideIcons,
		Icons:         icons,
	}
	raw, err := canonicalJSONBytes(out, true)
	if err != nil {
		return stats, err
	}
	if outPath == "" {
		outPath = filepath.Join(snapshotDir, "module-icons.json")
	}
	if err := os.MkdirAll(filepath.Dir(outPath), 0o755); err != nil {
		return stats, err
	}
	if err := os.WriteFile(outPath, raw, 0o644); err != nil {
		return stats, err
	}
	return stats, nil
}
