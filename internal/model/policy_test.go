package model

import "testing"

const validPolicy = `{
  "enabled": true,
  "policyVersion": 1,
  "eventMappings": [
    {
      "eventType": "game_completed",
      "pointsAction": "MINI_GAME_COMPLETION",
      "triggerMode": "once_per_session",
      "requiresValidation": true,
      "validationLevel": 1,
      "enabled": true
    },
    {
      "eventType": "level_completed",
      "pointsAction": "MINI_GAME_LEVEL_COMPLETED",
      "triggerMode": "per_event",
      "maxAwardsPerSession": 5,
      "requiresValidation": true,
      "validationLevel": 1,
      "enabled": true
    }
  ]
}`

func TestParsePolicyValid(t *testing.T) {
	cfg, err := ParsePolicyConfig([]byte(validPolicy))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if m := cfg.MappingFor("level_completed"); m == nil || m.MaxAwardsPerSession != 5 {
		t.Fatalf("mapping not found or wrong: %+v", m)
	}
	if m := cfg.MappingFor("game_start"); m != nil {
		t.Fatalf("unexpected mapping: %+v", m)
	}
}

func TestPolicyRejectsUnsafeOrInvalidConfig(t *testing.T) {
	cases := map[string]string{
		"duplicate event":  `{"enabled":true,"eventMappings":[{"eventType":"game_completed","pointsAction":"A_B","triggerMode":"per_event","enabled":true},{"eventType":"game_completed","pointsAction":"C_D","triggerMode":"per_event","enabled":true}]}`,
		"lowercase action": `{"enabled":true,"eventMappings":[{"eventType":"game_completed","pointsAction":"award","triggerMode":"per_event","enabled":true}]}`,
		"code action":      `{"enabled":true,"eventMappings":[{"eventType":"game_completed","pointsAction":"process.exit()","triggerMode":"per_event","enabled":true}]}`,
		"bad trigger":      `{"enabled":true,"eventMappings":[{"eventType":"game_completed","pointsAction":"A_B","triggerMode":"whenever","enabled":true}]}`,
		"empty mappings":   `{"enabled":true,"eventMappings":[]}`,
		"bad event type":   `{"enabled":true,"eventMappings":[{"eventType":"Bad Type","pointsAction":"A_B","triggerMode":"per_event","enabled":true}]}`,
		"negative max":     `{"enabled":true,"eventMappings":[{"eventType":"game_completed","pointsAction":"A_B","triggerMode":"per_event","maxAwardsPerSession":-1,"enabled":true}]}`,
		"bad level":        `{"enabled":true,"eventMappings":[{"eventType":"game_completed","pointsAction":"A_B","triggerMode":"per_event","validationLevel":9,"enabled":true}]}`,
		"points in config": `{"enabled":true,"eventMappings":[{"eventType":"game_completed","pointsAction":"A_B","triggerMode":"per_event","points":100,"enabled":true}]}`,
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := ParsePolicyConfig([]byte(body)); err == nil {
				t.Fatalf("expected an error for %s", name)
			}
		})
	}
}

func TestDisabledPolicyMayBeEmpty(t *testing.T) {
	if _, err := ParsePolicyConfig([]byte(`{"enabled":false,"eventMappings":[]}`)); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}
