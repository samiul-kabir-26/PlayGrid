package model

import (
	"strings"
	"testing"
)

const validManifest = `{
  "manifestVersion": 1,
  "gameId": "doodle-jump",
  "version": "1.0.0",
  "name": "Doodle Jump",
  "entry": "index.html",
  "orientation": "portrait",
  "integrationSdk": "1",
  "capabilities": ["score", "game-over"]
}`

func TestParseManifestValid(t *testing.T) {
	m, err := ParseManifest([]byte(validManifest))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if m.GameID != "doodle-jump" || m.Entry != "index.html" || m.Orientation != "portrait" {
		t.Fatalf("unexpected manifest: %+v", m)
	}
}

func TestParseManifestRejectsInvalidInputs(t *testing.T) {
	cases := map[string]string{
		"unknown field":        `{"manifestVersion":1,"gameId":"a-b-c","version":"1.0.0","name":"A","entry":"index.html","integrationSdk":"1","evil":true}`,
		"bad manifest version": `{"manifestVersion":2,"gameId":"a-b-c","version":"1.0.0","name":"A","entry":"index.html","integrationSdk":"1"}`,
		"bad game id":          `{"manifestVersion":1,"gameId":"Bad Game","version":"1.0.0","name":"A","entry":"index.html","integrationSdk":"1"}`,
		"bad version":          `{"manifestVersion":1,"gameId":"a-b-c","version":"latest","name":"A","entry":"index.html","integrationSdk":"1"}`,
		"traversal entry":      `{"manifestVersion":1,"gameId":"a-b-c","version":"1.0.0","name":"A","entry":"../index.html","integrationSdk":"1"}`,
		"absolute entry":       `{"manifestVersion":1,"gameId":"a-b-c","version":"1.0.0","name":"A","entry":"/index.html","integrationSdk":"1"}`,
		"unsupported sdk":      `{"manifestVersion":1,"gameId":"a-b-c","version":"1.0.0","name":"A","entry":"index.html","integrationSdk":"9"}`,
		"unsupported cap":      `{"manifestVersion":1,"gameId":"a-b-c","version":"1.0.0","name":"A","entry":"index.html","integrationSdk":"1","capabilities":["crypto"]}`,
		"missing name":         `{"manifestVersion":1,"gameId":"a-b-c","version":"1.0.0","entry":"index.html","integrationSdk":"1"}`,
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := ParseManifest([]byte(body)); err == nil {
				t.Fatalf("expected an error for %s", name)
			}
		})
	}
}

func TestManifestOrientationDefaultsToEither(t *testing.T) {
	body := strings.Replace(validManifest, `"orientation": "portrait",`, "", 1)
	m, err := ParseManifest([]byte(body))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if m.Orientation != "either" {
		t.Fatalf("orientation = %q, want either", m.Orientation)
	}
}
