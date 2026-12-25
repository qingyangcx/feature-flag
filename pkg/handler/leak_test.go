package handler

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/iterate-daily/feature-flag/pkg/constant"
	"github.com/iterate-daily/feature-flag/pkg/logger"
)

const listsFeature = `{"name": "lists", "key": "lists", "namespace": "web", "valid": true, "blacklist": ["black-1", "black-2"], "feature_values": [
	{"value": "off", "traffic": 500, "default": true, "whitelist": ["white-1", "white-2"]},
	{"value": "on", "traffic": 500, "whitelist": ["white-3"]}]}`

var listedIdentities = []string{"black-1", "black-2", "white-1", "white-2", "white-3"}

// captureLog returns the log of the test. Only the output is replaced, because
// the caches of other tests still use the logger.
func captureLog(t *testing.T) *bytes.Buffer {
	t.Helper()
	log := &bytes.Buffer{}
	logger.Logger.SetOutput(log)
	t.Cleanup(func() { logger.Logger.SetOutput(io.Discard) })
	return log
}

func checkNoOtherIdentity(t *testing.T, where, text, self string) {
	t.Helper()
	for _, identity := range listedIdentities {
		if identity != self && strings.Contains(text, identity) {
			t.Errorf("%s contains %s: %s", where, identity, text)
		}
	}
}

func TestSplitShowsNoOtherIdentity(t *testing.T) {
	tests := []struct {
		identity, reason string
		reasonType       int
	}{
		{"black-1", "hit blacklist", int(constant.ReasonTypeBlacklist)},
		{"white-1", "hit whitelist", int(constant.ReasonTypeWhitelist)},
		{"white-3", "hit whitelist", int(constant.ReasonTypeWhitelist)},
		{"someone", "hit by hash", int(constant.ReasonTypeHash)},
	}
	for _, tt := range tests {
		for name, filter := range map[string]string{"one feature": `, "feature_id": 1`, "namespace": ""} {
			t.Run(tt.identity+"/"+name, func(t *testing.T) {
				s := newServer(t, listsFeature)
				log := captureLog(t)
				recorder := s.send("GET", "/split", fmt.Sprintf(`{"namespace": "web", "identity": %q%s}`, tt.identity, filter))
				logger.Logger.SetOutput(io.Discard)
				body := recorder.Body.String()
				want := fmt.Sprintf(`"reason":%q,"reason_type":%d}`, tt.reason, tt.reasonType)
				if recorder.Code != http.StatusOK || !strings.Contains(body, want) {
					t.Errorf("status %d, body %s, want %s", recorder.Code, body, want)
				}
				checkNoOtherIdentity(t, "response", body, tt.identity)
				if !strings.Contains(log.String(), "split finish") {
					t.Errorf("log was not captured: %s", log)
				}
				checkNoOtherIdentity(t, "log", log.String(), tt.identity)
			})
		}
	}
}

func TestChangesDoNotLogLists(t *testing.T) {
	tests := []struct{ name, method, path, body, logged string }{
		{"create feature", "POST", "/feature", strings.Replace(listsFeature, `"key": "lists"`, `"key": "second"`, 1), "blacklist=2 identities"},
		{"modify feature", "PATCH", "/feature/1", `{"blacklist": ["black-1", "black-2"]}`, "blacklist=2 identities"},
		{"create value", "POST", "/feature_value", `{"feature_id": 1, "value": "new", "traffic": 0, "whitelist": ["new-1"]}`, "whitelist=1 identities"},
		{"modify value", "PATCH", "/feature_value/2", `{"feature_id": 1, "whitelist": ["white-1", "white-2"]}`, "whitelist=2 identities"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := newServer(t, listsFeature)
			log := captureLog(t)
			recorder := s.send(tt.method, tt.path, tt.body)
			logger.Logger.SetOutput(io.Discard)
			if recorder.Code != http.StatusOK {
				t.Fatalf("status %d, body %s", recorder.Code, recorder.Body)
			}
			if !strings.Contains(log.String(), tt.logged) {
				t.Errorf("log = %s, want %s", log, tt.logged)
			}
			checkNoOtherIdentity(t, "log", log.String(), "")
			if strings.Contains(log.String(), "new-1") {
				t.Errorf("log contains new-1: %s", log)
			}
		})
	}
}
