package profile_test

import (
	"encoding/json"
	"testing"
	"time"

	"gopkg.in/yaml.v3"

	"forklient/internal/profile"
)

type durHolder struct {
	D profile.Duration `yaml:"d" json:"d"`
}

func TestDurationYAMLParsing(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want time.Duration
		err  bool
	}{
		{"minutes", `"3m"`, 3 * time.Minute, false},
		{"hours", `"24h"`, 24 * time.Hour, false},
		{"millis", `"500ms"`, 500 * time.Millisecond, false},
		{"empty", `""`, 0, false},
		{"null", `null`, 0, false},
		{"int seconds", `5`, 5 * time.Second, false},
		{"float seconds", `1.5`, 1500 * time.Millisecond, false},
		{"invalid", `"abc"`, 0, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var h durHolder
			err := yaml.Unmarshal([]byte("d: "+tc.in+"\n"), &h)
			if tc.err {
				if err == nil {
					t.Fatalf("expected error, got %v", h.D.D())
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if h.D.D() != tc.want {
				t.Fatalf("got %v, want %v", h.D.D(), tc.want)
			}
		})
	}
}

func TestDurationRoundTrip(t *testing.T) {
	for _, want := range []time.Duration{0, 500 * time.Millisecond, 3 * time.Minute, 24 * time.Hour} {
		h := durHolder{D: profile.Duration(want)}
		y, err := yaml.Marshal(h)
		if err != nil {
			t.Fatalf("yaml marshal: %v", err)
		}
		var yg durHolder
		if err := yaml.Unmarshal(y, &yg); err != nil {
			t.Fatalf("yaml unmarshal: %v", err)
		}
		if yg.D.D() != want {
			t.Fatalf("yaml round trip: got %v want %v (%s)", yg.D.D(), want, y)
		}

		j, err := json.Marshal(h)
		if err != nil {
			t.Fatalf("json marshal: %v", err)
		}
		var jg durHolder
		if err := json.Unmarshal(j, &jg); err != nil {
			t.Fatalf("json unmarshal: %v", err)
		}
		if jg.D.D() != want {
			t.Fatalf("json round trip: got %v want %v (%s)", jg.D.D(), want, j)
		}
	}
}

func TestDurationJSONValues(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want time.Duration
		err  bool
	}{
		{"string", `{"d":"3m"}`, 3 * time.Minute, false},
		{"number", `{"d":90}`, 90 * time.Second, false},
		{"empty", `{"d":""}`, 0, false},
		{"null", `{"d":null}`, 0, false},
		{"invalid", `{"d":"abc"}`, 0, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var h durHolder
			err := json.Unmarshal([]byte(tc.in), &h)
			if tc.err {
				if err == nil {
					t.Fatalf("expected error, got %v", h.D.D())
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if h.D.D() != tc.want {
				t.Fatalf("got %v, want %v", h.D.D(), tc.want)
			}
		})
	}
}

func TestDurationMarshalIsString(t *testing.T) {
	j, err := json.Marshal(durHolder{D: profile.Duration(3 * time.Minute)})
	if err != nil {
		t.Fatal(err)
	}
	if string(j) != `{"d":"3m0s"}` {
		t.Fatalf("got %s", j)
	}
	y, err := yaml.Marshal(durHolder{D: profile.Duration(3 * time.Minute)})
	if err != nil {
		t.Fatal(err)
	}
	if string(y) != "d: 3m0s\n" {
		t.Fatalf("got %q", y)
	}
	if got := profile.Duration(3 * time.Minute).String(); got != "3m0s" {
		t.Fatalf("String: got %q", got)
	}
}
