// Package publisher decouples catalog data generation from publishing targets
// so future migrations to GitHub Pages or Release Assets require zero changes
// to the core processing engine.
//
//	Catalog Go Engine -> dist/ Artifacts -> Publisher
//	                                        ├── GitPublisher     (current: data orphan branch)
//	                                        ├── PagesPublisher   (future: GitHub Pages)
//	                                        └── ReleasePublisher (future: GitHub Release Assets)
package publisher

import (
	"context"
	"errors"
)

// ErrNotEnabled is returned by reserved publishers when invoked in live mode.
var ErrNotEnabled = errors.New("publisher backend is reserved for a future phase and not enabled")

// ArtifactFile maps a local source file to a destination path in the target.
type ArtifactFile struct {
	Src  string `json:"src"`
	Dest string `json:"dest"`
}

// ArtifactSet describes one immutable or incremental publishing payload.
type ArtifactSet struct {
	Files      []ArtifactFile `json:"files"`
	DeleteDirs []string       `json:"deleteDirs,omitempty"` // dirs to replace cleanly before copying Files
	Message    string         `json:"message"`
	Tag        string         `json:"tag,omitempty"`
}

// PublishResult describes the outcome of a Publish call.
type PublishResult struct {
	Target  string `json:"target"`
	Ref     string `json:"ref,omitempty"`
	Commit  string `json:"commit,omitempty"`
	Skipped bool   `json:"skipped"`
	Reason  string `json:"reason,omitempty"`
}

// Publisher is the unified publishing interface for KolaFlow/catalog.
type Publisher interface {
	Name() string
	Publish(ctx context.Context, set ArtifactSet) (PublishResult, error)
}
