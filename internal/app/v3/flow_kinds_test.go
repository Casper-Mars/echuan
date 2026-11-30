package v3

import (
	"strings"
	"testing"

	"github.com/Casper-Mars/echuan/internal/domain/enum"
	"github.com/Casper-Mars/echuan/internal/platform"
)

// TestResolveKindAcceptsPlatformKinds pins the resolver contract of config scheme
// 3 (§4.3): the two platform task types resolve by name and by Chinese label
// before the configuration is consulted, while the business kinds keep resolving
// by name, label and numeric id.
func TestResolveKindAcceptsPlatformKinds(t *testing.T) {
	svc := New(nil).WithFlow(platform.DefaultFlowProfile())

	cases := []struct {
		in   string
		want enum.TaskKind
	}{
		{"orchestrate", enum.Orchestrate},
		{"编排", enum.Orchestrate},
		{"5", enum.Orchestrate},
		{"settle", enum.Settle},
		{"结算", enum.Settle},
		{"6", enum.Settle},
		{"requirement", enum.Requirement},
		{"需求", enum.Requirement},
		{"2", enum.Design},
		{"dev", enum.Dev},
	}
	for _, tc := range cases {
		got, err := svc.ResolveKind(tc.in)
		if err != nil {
			t.Errorf("ResolveKind(%q) error: %v", tc.in, err)
			continue
		}
		if got != tc.want {
			t.Errorf("ResolveKind(%q) = %d, want %d", tc.in, int(got), int(tc.want))
		}
	}
}

// TestAvailableStagesListsBusinessKindsOnly is the other half of §4.3: the list
// every 400 carries must not offer the platform task types, because a client that
// copies a value out of it would be asking for a task the platform alone creates.
func TestAvailableStagesListsBusinessKindsOnly(t *testing.T) {
	svc := New(nil).WithFlow(platform.DefaultFlowProfile())

	available := svc.AvailableStages()
	for _, want := range []string{"requirement(需求)", "design(方案)", "breakdown(拆解)", "dev(开发)"} {
		if !strings.Contains(available, want) {
			t.Errorf("AvailableStages() = %q, want it to list %q", available, want)
		}
	}
	for _, unwanted := range []string{"orchestrate", "编排", "settle", "结算"} {
		if strings.Contains(available, unwanted) {
			t.Errorf("AvailableStages() = %q, must not list the platform kind %q", available, unwanted)
		}
	}

	if _, err := svc.ResolveKind("nope"); err == nil {
		t.Fatal("ResolveKind(nope) succeeded, want a 400-style error")
	} else if strings.Contains(err.Error(), "编排") || strings.Contains(err.Error(), "orchestrate") {
		t.Errorf("unknown-kind error offers a platform kind: %v", err)
	}
}

// TestKindLookupAnswersBusinessKinds covers the lookup the API projects task rows
// with: a configured business kind answers, a platform id does not (the API asks
// platform.PlatformKindByID for those instead, so the two tables never mix).
func TestKindLookupAnswersBusinessKinds(t *testing.T) {
	svc := New(nil).WithFlow(platform.DefaultFlowProfile())

	kind, ok := svc.Kind(enum.Design)
	if !ok || kind.Name != "design" || kind.Label != "方案" || kind.Material != "design" {
		t.Errorf("Kind(design) = %+v, %t", kind, ok)
	}
	if _, ok := svc.Kind(enum.Orchestrate); ok {
		t.Error("Kind(orchestrate) resolved from the business kind table")
	}
}

// TestWithFlowIgnoresHalfEmptyFlow keeps a caller bug from becoming a silent empty
// flow: a zero FlowConfig must not replace the built-in default.
func TestWithFlowIgnoresHalfEmptyFlow(t *testing.T) {
	svc := New(nil).WithFlow(platform.FlowConfig{})
	if got := len(svc.Flow().Stages); got != 3 {
		t.Errorf("stages after a zero flow = %d, want the built-in three", got)
	}
	svc = New(nil).WithFlow(platform.FlowConfig{Kinds: platform.DefaultFlowProfile().Kinds})
	if got := len(svc.Flow().Stages); got != 3 {
		t.Errorf("stages after a kinds-only flow = %d, want the built-in three", got)
	}
}
