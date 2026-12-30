package assemblygraph_test

import (
	"testing"

	"github.com/behaviorengineering/typology/internal/evidence"
	"github.com/behaviorengineering/typology/internal/sourceindex"
	"github.com/behaviorengineering/typology/pkg/assemblygraph"
)

const (
	yardPath  = "internal/yard"
	pressPath = "internal/press"
)

// yardHarvest is a container at internal/yard, imported by internal/press.
func yardHarvest(container sourceindex.RoleNode, signs *sourceindex.ContainerSigns, role string, use sourceindex.ImportUse) evidence.Result {
	container.Path, container.Language = yardPath, sourceindex.LangGo
	return evidence.Result{
		Graph: map[string][]string{yardPath: {}, pressPath: {yardPath}},
		Topo: sourceindex.RoleTopology{Packages: []sourceindex.RoleNode{
			container, {Path: pressPath, Role: role, Language: sourceindex.LangGo},
		}},
		Index: sourceindex.Index{Packages: map[string]sourceindex.PackageEvidence{
			"go:" + yardPath: {Path: yardPath, Language: sourceindex.LangGo, GlobalAccessors: []string{"Default"}, ContainerSigns: signs},
			"go:" + pressPath: {
				Path: pressPath, Language: sourceindex.LangGo,
				ImportUses: map[string]sourceindex.ImportUse{"go:" + yardPath: use},
			},
		}},
	}
}

// Whether an accessor of a framework container makes a locator depends on who
// calls it, what it hands out and whether the caller only registers services.
func TestFromHarvest_goContainerUse(t *testing.T) {
	t.Parallel()
	called := sourceindex.ImportUse{Names: []string{"Default"}}
	wires := sourceindex.ImportUse{Names: []string{"Default"}, WiresOnly: []string{"Default"}}
	for name, tc := range map[string]struct {
		role, handsOut string
		use            sourceindex.ImportUse
		want           string
	}{
		"container":                 {sourceindex.RoleAdapter, sourceindex.HandsOutContainer, called, assemblygraph.CaseLocator},
		"container for an unknown":  {sourceindex.RoleUnknown, sourceindex.HandsOutContainer, called, assemblygraph.CaseLocator},
		"container to an entry":     {sourceindex.RoleEntrypoint, sourceindex.HandsOutContainer, called, assemblygraph.CaseRoot},
		"container to a command":    {sourceindex.RoleCLI, sourceindex.HandsOutContainer, called, assemblygraph.CaseRoot},
		"container to register in":  {sourceindex.RoleAdapter, sourceindex.HandsOutContainer, wires, assemblygraph.CaseRoot},
		"service while registering": {sourceindex.RoleAdapter, sourceindex.HandsOutService, wires, assemblygraph.CaseLocator},
		"holder":                    {sourceindex.RoleAdapter, sourceindex.HandsOutHolder, called, assemblygraph.CaseLocator},
		"another value":             {sourceindex.RoleAdapter, sourceindex.HandsOutOther, called, ""},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			signs := &sourceindex.ContainerSigns{Accessors: map[string]string{"Default": tc.handsOut}}
			g := assemblygraph.FromHarvest(yardHarvest(sourceindex.RoleNode{Role: sourceindex.RoleContainer}, signs, tc.role, tc.use))
			if len(g.Edges) != 1 {
				t.Fatalf("edges = %+v, want one", g.Edges)
			}
			if e := g.Edges[0]; e.ContainerCase != tc.want || e.WrongWay != (tc.want == assemblygraph.CaseLocator) {
				t.Errorf("case %q, wrongWay %v, want %q", e.ContainerCase, e.WrongWay, tc.want)
			}
		})
	}
}

// A suspected container needs a review only when a package looks services up
// in it. Its cables are never judged.
func TestFromHarvest_goContainerReview(t *testing.T) {
	t.Parallel()
	suspect := sourceindex.RoleNode{Role: sourceindex.RoleUnknown, CandidateRole: sourceindex.RoleContainer}
	signs := &sourceindex.ContainerSigns{Accessors: map[string]string{"Default": sourceindex.HandsOutHolder}}
	for name, tc := range map[string]struct {
		role, used string
		want       bool
	}{
		"looked up":            {sourceindex.RoleAdapter, "Default", true},
		"looked up by a start": {sourceindex.RoleEntrypoint, "Default", false},
		"another name":         {sourceindex.RoleAdapter, "Version", false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			g := assemblygraph.FromHarvest(yardHarvest(suspect, signs, tc.role, sourceindex.ImportUse{Names: []string{tc.used}}))
			for _, n := range g.Nodes {
				if want := tc.want && n.Path == yardPath; n.NeedsReview != want {
					t.Errorf("%s needsReview = %v, want %v", n.Path, n.NeedsReview, want)
				}
			}
			for _, e := range g.Edges {
				if e.WrongWay || e.ContainerCase != "" {
					t.Errorf("cable judged: %+v", e)
				}
			}
		})
	}
}
