package model

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
)

// Manifest is the required game-manifest.json at the root of every bundle.
type Manifest struct {
	ManifestVersion int      `json:"manifestVersion"`
	GameID          string   `json:"gameId"`
	Version         string   `json:"version"`
	Name            string   `json:"name"`
	Entry           string   `json:"entry"`
	Orientation     string   `json:"orientation"`
	IntegrationSDK  string   `json:"integrationSdk"`
	Capabilities    []string `json:"capabilities"`
}

var (
	slugPattern    = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{1,62}[a-z0-9]$`)
	versionPattern = regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+([.-][0-9A-Za-z.-]+)?$`)
	entryPattern   = regexp.MustCompile(`^[A-Za-z0-9._/-]+$`)
	supportedSDKs  = map[string]bool{"1": true}
	supportedCaps  = map[string]bool{
		"score": true, "game-over": true, "pause": true, "levels": true,
		"completion": true, "custom-events": true,
	}
)

// ParseManifest strictly decodes a manifest and validates its fields.
func ParseManifest(data []byte) (*Manifest, error) {
	var m Manifest
	dec := json.NewDecoder(strings.NewReader(string(data)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&m); err != nil {
		return nil, fmt.Errorf("manifest is not valid JSON: %w", err)
	}
	if err := m.Validate(); err != nil {
		return nil, err
	}
	return &m, nil
}

// Validate checks manifest field constraints. It does not check filesystem
// existence of the entry file; the archive validator does that.
func (m *Manifest) Validate() error {
	if m.ManifestVersion != 1 {
		return fmt.Errorf("manifestVersion must be 1")
	}
	if !slugPattern.MatchString(m.GameID) {
		return fmt.Errorf("gameId must be a lowercase slug (3-64 chars, letters, digits, hyphens)")
	}
	if !versionPattern.MatchString(m.Version) {
		return fmt.Errorf("version must be semver-like, e.g. 1.0.0")
	}
	if strings.TrimSpace(m.Name) == "" || len(m.Name) > 120 {
		return fmt.Errorf("name is required and must be at most 120 characters")
	}
	if !entryPattern.MatchString(m.Entry) || strings.HasPrefix(m.Entry, "/") ||
		strings.Contains(m.Entry, "..") || !strings.Contains(m.Entry, ".") {
		return fmt.Errorf("entry must be a relative path inside the bundle")
	}
	if m.Orientation == "" {
		m.Orientation = "either"
	}
	switch m.Orientation {
	case "portrait", "landscape", "either":
	default:
		return fmt.Errorf("orientation must be portrait, landscape or either")
	}
	if !supportedSDKs[m.IntegrationSDK] {
		return fmt.Errorf("unsupported integrationSdk %q (supported: 1)", m.IntegrationSDK)
	}
	for _, c := range m.Capabilities {
		if !supportedCaps[c] {
			return fmt.Errorf("unsupported capability %q", c)
		}
	}
	return nil
}

// Map returns the manifest as a generic map for JSONB persistence.
func (m *Manifest) Map() map[string]interface{} {
	raw, _ := json.Marshal(m)
	var out map[string]interface{}
	_ = json.Unmarshal(raw, &out)
	return out
}
