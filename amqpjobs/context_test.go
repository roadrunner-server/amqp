package amqpjobs

import (
	"encoding/json/jsontext"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestItemContextJSON(t *testing.T) {
	tests := []struct {
		name        string
		job         string
		headers     map[string][]string
		wantJob     string
		wantHeaders string
	}{
		{name: "nil headers", job: "Job", wantJob: `"Job"`, wantHeaders: `{}`},
		{name: "nil header values", job: "Job", headers: map[string][]string{"values": nil}, wantJob: `"Job"`, wantHeaders: `{"values":[]}`},
		{name: "invalid job text", job: "\xff", wantJob: "\"\ufffd\"", wantHeaders: `{}`},
		{name: "invalid header text", job: "Job", headers: map[string][]string{"values": {"\xff"}}, wantJob: `"Job"`, wantHeaders: "{\"values\":[\"\ufffd\"]}"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			item := &Item{Job: tc.job, headers: tc.headers, Options: &Options{Pipeline: "test"}}
			data, err := item.Context()
			require.NoError(t, err)
			require.True(t, jsontext.Value(data).IsValid())
			require.Contains(t, string(data), `"job":`+tc.wantJob)
			require.Contains(t, string(data), `"headers":`+tc.wantHeaders)
		})
	}
}
