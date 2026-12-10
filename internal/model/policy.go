package model

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
)

// PolicyConfig is the constrained, admin-authored points mapping. It never
// contains executable code or point amounts: the Points Engine owns awards.
type PolicyConfig struct {
	Enabled       bool           `json:"enabled"`
	PolicyVersion int            `json:"policyVersion"`
	EventMappings []EventMapping `json:"eventMappings"`
}

type EventMapping struct {
	EventType           string `json:"eventType"`
	PointsAction        string `json:"pointsAction"`
	TriggerMode         string `json:"triggerMode"`
	MaxAwardsPerSession int    `json:"maxAwardsPerSession,omitempty"`
	RequiresValidation  bool   `json:"requiresValidation"`
	ValidationLevel     int    `json:"validationLevel,omitempty"`
	Enabled             bool   `json:"enabled"`
}

var (
	eventTypePattern  = regexp.MustCompile(`^[a-z][a-z0-9_]{1,63}$`)
	pointsActionRegex = regexp.MustCompile(`^[A-Z][A-Z0-9_]{1,63}$`)
)

// ParsePolicyConfig strictly decodes and validates an admin policy payload.
func ParsePolicyConfig(data []byte) (*PolicyConfig, error) {
	var c PolicyConfig
	dec := json.NewDecoder(strings.NewReader(string(data)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&c); err != nil {
		return nil, fmt.Errorf("policy configuration is not valid JSON: %w", err)
	}
	if err := c.Validate(); err != nil {
		return nil, err
	}
	return &c, nil
}

// Validate enforces the constrained policy schema.
func (c *PolicyConfig) Validate() error {
	if c.PolicyVersion < 0 {
		return fmt.Errorf("policyVersion must be >= 0")
	}
	if !c.Enabled {
		return nil
	}
	if len(c.EventMappings) == 0 {
		return fmt.Errorf("at least one event mapping is required when points are enabled")
	}
	seen := map[string]bool{}
	for i, m := range c.EventMappings {
		if !eventTypePattern.MatchString(m.EventType) {
			return fmt.Errorf("eventMappings[%d].eventType must be a snake_case event name", i)
		}
		if seen[m.EventType] {
			return fmt.Errorf("duplicate mapping for event type %q", m.EventType)
		}
		seen[m.EventType] = true
		if !pointsActionRegex.MatchString(m.PointsAction) {
			return fmt.Errorf("eventMappings[%d].pointsAction must be an uppercase action identifier", i)
		}
		switch m.TriggerMode {
		case "per_event", "once_per_session":
		default:
			return fmt.Errorf("eventMappings[%d].triggerMode must be per_event or once_per_session", i)
		}
		if m.MaxAwardsPerSession < 0 {
			return fmt.Errorf("eventMappings[%d].maxAwardsPerSession must be >= 0", i)
		}
		if m.ValidationLevel < 0 || m.ValidationLevel > 3 {
			return fmt.Errorf("eventMappings[%d].validationLevel must be between 0 and 3", i)
		}
	}
	return nil
}

// MappingFor returns the enabled mapping for an event type, if any.
func (c *PolicyConfig) MappingFor(eventType string) *EventMapping {
	if c == nil || !c.Enabled {
		return nil
	}
	for i := range c.EventMappings {
		if c.EventMappings[i].EventType == eventType && c.EventMappings[i].Enabled {
			return &c.EventMappings[i]
		}
	}
	return nil
}
