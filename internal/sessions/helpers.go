package sessions

import (
	"encoding/json"
	"strings"
)

func jsonMarshal(v interface{}) ([]byte, error) { return json.Marshal(v) }

func jsonUnmarshal(b []byte, v interface{}) error { return json.Unmarshal(b, v) }

func joinAnd(conds []string) string { return strings.Join(conds, " AND ") }
