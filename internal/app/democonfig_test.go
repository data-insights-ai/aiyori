// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package app

import (
	"strings"
	"testing"
	"time"

	"github.com/data-insights-ai/aiyori/internal/app/settings"
)

// Demo mode is off unless DEMO_MODE=true says otherwise, and off it
// changes nothing: no demo option, the audit log and the sessions as
// always.
func TestDemoModeIsOffByDefaultAndChangesNothing(t *testing.T) {
	setServeEnv(t, map[string]string{})
	serve, err := loadServeConfig()
	if err != nil {
		t.Fatal(err)
	}
	if serve.demo.On || serve.audit.Discard || serve.demo.SessionLength() != 0 {
		t.Errorf("demo mode is on by default: %+v", serve.demo)
	}
	workEnv(t, map[string]string{})
	work, err := loadWorkConfig()
	if err != nil || work.audit.Discard || work.demo.On {
		t.Errorf("the work role in demo mode by default: %+v, %v", work.demo, err)
	}
}

func TestDemoModeBoundsVisitsAndKeepsNoAuditLog(t *testing.T) {
	setServeEnv(t, map[string]string{"DEMO_MODE": "true", "DEMO_LANGUAGE": "es", "DEMO_VISIT_LENGTH": "30m"})
	serve, err := loadServeConfig()
	if err != nil {
		t.Fatal(err)
	}
	if !serve.audit.Discard || serve.demo.SessionLength() != 30*time.Minute || serve.demo.MaxVisitors != settings.DefaultDemoMaxVisitors {
		t.Errorf("demo mode keeps an audit log or unbounded visits: %+v", serve.demo)
	}
	if d := serve.demo.Settings(nil); !serve.demo.On || d == nil || d.Language != "es" {
		t.Errorf("identity's demo mode %+v", d)
	}
	workEnv(t, map[string]string{"DEMO_MODE": "true"})
	if work, err := loadWorkConfig(); err != nil || !work.audit.Discard || !work.demo.On {
		t.Errorf("the work role in demo mode %+v, %v", work.demo, err)
	}
}

func TestDemoSettingsAreChecked(t *testing.T) {
	for name, env := range map[string]map[string]string{
		"mode":     {"DEMO_MODE": "yes"},
		"language": {"DEMO_LANGUAGE": "fr"},
		"visitors": {"DEMO_MAX_VISITORS": "0"},
		"rate":     {"DEMO_VISITS_PER_ADDRESS": "many"},
		"length":   {"DEMO_VISIT_LENGTH": "long"},
		"storage":  {"DEMO_MODE": "true", "STORAGE": "s3"},
	} {
		t.Run(name, func(t *testing.T) {
			setServeEnv(t, env)
			if _, err := loadServeConfig(); err == nil || !strings.Contains(err.Error(), "DEMO_") {
				t.Errorf("accepted: %v", err)
			}
		})
	}
}
