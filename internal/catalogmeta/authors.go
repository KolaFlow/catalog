package catalogmeta

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// AuthorProfile holds public author display metadata (no claim/admin permissions).
type AuthorProfile struct {
	GitHub      string   `json:"github"`
	DisplayName string   `json:"displayName"`
	Avatar      string   `json:"avatar"`
	Homepage    string   `json:"homepage,omitempty"`
	Telegram    string   `json:"telegram,omitempty"`
	Sources     []string `json:"sources"`
}

// AuthorsDoc is written to catalog/authors.json.
type AuthorsDoc struct {
	SchemaVersion int                      `json:"schemaVersion"`
	Authors       map[string]AuthorProfile `json:"authors"`
}

var knownAuthors = map[string]struct {
	DisplayName string
	Homepage    string
	Telegram    string
}{
	"xingjiu29":     {DisplayName: "杏九", Homepage: "https://xingjiu29.github.io/XinG9/", Telegram: "https://t.me/XinG9102"},
	"zhiaon":        {DisplayName: "Zhiaon", Homepage: "https://zhiaon.top"},
	"hey-sayiwanna": {DisplayName: "Hey-sayiwanna", Homepage: "https://hey-sayiwanna.github.io/Surge-Modules/"},
	"sukkaw":        {DisplayName: "Sukka", Homepage: "https://ruleset.skk.moe"},
	"nsringo":       {DisplayName: "NSRingo", Homepage: "https://github.com/NSRingo"},
	"virgilclyne":   {DisplayName: "VirgilClyne", Homepage: "https://github.com/VirgilClyne"},
	"fmz200":        {DisplayName: "fmz200", Homepage: "https://github.com/fmz200"},
	"nekosayax":     {DisplayName: "nekosayax", Homepage: "https://github.com/nekosayax"},
	"nobyda":        {DisplayName: "NobyDa", Homepage: "https://github.com/NobyDa"},
}

// BuildAuthors merges all owners from sources.json with any existing manual fields in authorsPath.
func BuildAuthors(sourcesPath, authorsPath string) (int, error) {
	srcRaw, err := os.ReadFile(sourcesPath)
	if err != nil {
		return 0, err
	}
	var srcDoc struct {
		Sources []struct {
			SourceID string `json:"sourceId"`
			Owner    string `json:"owner"`
			Repo     string `json:"repo"`
			Homepage string `json:"homepage"`
			Enabled  bool   `json:"enabled"`
		} `json:"sources"`
	}
	if err := json.Unmarshal(srcRaw, &srcDoc); err != nil {
		return 0, err
	}

	existing := AuthorsDoc{SchemaVersion: 1, Authors: make(map[string]AuthorProfile)}
	if prevRaw, err := os.ReadFile(authorsPath); err == nil {
		_ = json.Unmarshal(prevRaw, &existing)
		if existing.Authors == nil {
			existing.Authors = make(map[string]AuthorProfile)
		}
	}

	grouped := make(map[string][]string)
	displayOwner := make(map[string]string)
	defaultHome := make(map[string]string)

	for _, s := range srcDoc.Sources {
		if !s.Enabled {
			continue
		}
		owner := strings.TrimSpace(s.Owner)
		if owner == "" && strings.Contains(s.Repo, "/") {
			owner = strings.SplitN(s.Repo, "/", 2)[0]
		}
		if owner == "" {
			continue
		}
		key := strings.ToLower(owner)
		grouped[key] = append(grouped[key], s.SourceID)
		if _, ok := displayOwner[key]; !ok {
			displayOwner[key] = owner
		}
		if defaultHome[key] == "" && s.Homepage != "" {
			defaultHome[key] = s.Homepage
		}
	}

	keys := make([]string, 0, len(grouped))
	for k := range grouped {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	out := AuthorsDoc{SchemaVersion: 1, Authors: make(map[string]AuthorProfile, len(keys))}
	for _, key := range keys {
		sources := grouped[key]
		sort.Strings(sources)

		owner := displayOwner[key]
		prof := existing.Authors[key]
		if prof.GitHub == "" {
			prof.GitHub = owner
		}
		if known, ok := knownAuthors[key]; ok {
			if prof.DisplayName == "" || prof.DisplayName == prof.GitHub {
				prof.DisplayName = known.DisplayName
			}
			if prof.Homepage == "" {
				prof.Homepage = known.Homepage
			}
			if prof.Telegram == "" {
				prof.Telegram = known.Telegram
			}
		}
		if prof.DisplayName == "" {
			prof.DisplayName = owner
		}
		if prof.Avatar == "" {
			prof.Avatar = fmt.Sprintf("https://github.com/%s.png", owner)
		}
		if prof.Homepage == "" {
			prof.Homepage = defaultHome[key]
		}
		prof.Sources = sources
		out.Authors[key] = prof
	}

	if err := os.MkdirAll(filepath.Dir(authorsPath), 0o755); err != nil {
		return 0, err
	}
	return len(out.Authors), writeJSON(authorsPath, out)
}
