package sourceindex

import "testing"

func TestIsAppRunner_keepsOtherRoles(t *testing.T) {
	t.Parallel()

	ev := PackageEvidence{Language: LangGo, ExportedFuncs: []string{"Run"}}
	roleOf := map[string]string{"cmd/tool": RoleEntrypoint}
	importers := []string{"cmd/tool"}

	cases := []struct {
		role string
		want bool
	}{
		{RoleAdapter, true},
		{RoleUnknown, true},
		{RoleExecRunner, false},
		{RoleServer, false},
		{RoleCLI, false},
	}
	for _, tc := range cases {
		if got := isAppRunner(ev, tc.role, importers, roleOf); got != tc.want {
			t.Errorf("role %q: app runner %v, want %v", tc.role, got, tc.want)
		}
	}

	ts := PackageEvidence{Language: "typescript", ExportedFuncs: []string{"Run"}}
	if isAppRunner(ts, RoleUnknown, importers, roleOf) {
		t.Error("typescript package: app runner true, want false")
	}
}
