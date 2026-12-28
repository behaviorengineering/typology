package sourceindex

import (
	"go/ast"
	"go/token"
	"slices"
	"strconv"
	"strings"
)

// CommandSigns counts what a Go package's hand-written code does to define or
// run commands. An import of a command-line library is not among them, and nor
// is a method named Execute: shared helpers and templates have those too.
type CommandSigns struct {
	// Builds counts commands and command-line programs built with a library.
	Builds int `json:"builds,omitempty"`
	// Runs counts Run(args []string) int methods, the shape of a command that
	// a library runs through an interface.
	Runs int `json:"runs,omitempty"`
	// CommandLines and FuncLines size the code that builds a command or is
	// handed one against all functions.
	CommandLines int `json:"commandLines,omitempty"`
	FuncLines    int `json:"funcLines,omitempty"`
}

// commandCall says what to do with a Go package that may be a command-line tool.
type commandCall int

const (
	commandNo    commandCall = iota // it builds no command
	commandDoubt                    // it builds one, in a small part of its code
	commandYes                      // commands are part of its work
)

// commandMinShare is the smallest part of a package's function lines, as one
// in so many, that must be command code.
const commandMinShare = 5

// judgeCommand decides whether a Go package is a command-line tool. It must
// not be called on a nil receiver, which means the bodies were not read.
//
// The rule was tried on 32 open-source Go projects: reviewers read 45 of 48
// packages it labels as commands.
func (s *CommandSigns) judgeCommand() commandCall {
	switch {
	case s.Builds+s.Runs == 0:
		return commandNo
	case s.CommandLines*commandMinShare >= s.FuncLines:
		return commandYes
	default:
		return commandDoubt
	}
}

func (s *CommandSigns) evidence() []string {
	if s == nil || s.Builds+s.Runs == 0 {
		return nil
	}
	return []string{"builds_commands:" + strconv.Itoa(s.Builds+s.Runs)}
}

// settleCommands gives Go packages the cli role by what their code does. A
// package whose other evidence settled another role keeps it. A doubtful one is
// published as unknown, so no cable is judged on it.
func settleCommands(paths []string, nodes []RoleNode, byPath map[string]RoleNode, idx Index) {
	for i, p := range paths {
		ev, node := idx.Packages[p], nodes[i]
		if node.Language != LangGo || ev.CommandSigns == nil || node.Role != RoleCLI && node.Role != RoleUnknown {
			continue
		}
		switch ev.CommandSigns.judgeCommand() {
		case commandYes:
			node.Role, node.CandidateRole, node.Confidence = RoleCLI, "", confidenceStage2
			node.Evidence, node.InspectedStage = cliEvidence(ev), 2
		case commandDoubt:
			if node.Role == RoleUnknown && node.CandidateRole != "" {
				continue
			}
			node.Role, node.CandidateRole, node.Confidence = RoleUnknown, RoleCLI, confidenceConflict
			node.Evidence, node.InspectedStage = cliEvidence(ev), 2
		case commandNo:
			continue
		}
		node.Modifiers = collectModifiers(ev, node.Role)
		nodes[i] = node
		indexRoleNode(byPath, p, ev, node)
	}
}

// goCommandLibraries are parts of the import paths of command-line libraries.
var goCommandLibraries = []string{
	"spf13/cobra", "urfave/cli", "alecthomas/kingpin", "alecthomas/kong", "mitchellh/cli", "hashicorp/cli",
	"ipfs/go-ipfs-cmds", "jessevdk/go-flags", "peterbourgon/ff", "coder/serpent",
}

func isCommandLibrary(from string) bool {
	return from != "" && slices.ContainsFunc(goCommandLibraries, func(lib string) bool { return strings.Contains(from, lib) })
}

// goCommandType is what most command-line libraries call a command.
const goCommandType = "Command"

// isCommandValue reports a library's type for a command or a whole program.
func isCommandValue(from, name string) bool {
	return (name == goCommandType || name == "App") && isCommandLibrary(from)
}

// isCommandParam reports a type that a library hands to a command's code.
func isCommandParam(from, name string) bool {
	switch name {
	case goCommandType, goContextType, "Request", "ParseContext", "Invocation":
		return isCommandLibrary(from)
	}
	return false
}

// buildsProgram reports a call that starts a command-line program's definition.
//
//nolint:goconst // the rule reads best as the function names it lists.
func buildsProgram(from, name string) bool {
	switch {
	case !isCommandLibrary(from):
		return false
	case strings.Contains(from, "kingpin"):
		return name == constructorNew
	case strings.Contains(from, "kong"):
		return name == constructorNew || name == "Parse" || name == "Must"
	case strings.Contains(from, "go-flags"):
		return name == "NewParser" || name == "Parse"
	case strings.Contains(from, "urfave/cli"):
		return name == "NewApp"
	}
	return name == "NewCLI"
}

// addCode sizes one function, or one group of package-level values.
func (s *CommandSigns) addCode(lines, builds int, command bool) {
	s.Builds += builds
	s.FuncLines += lines
	if command || builds > 0 {
		s.CommandLines += lines
	}
}

// add reads one file. Generated files are skipped.
func (s *CommandSigns) add(fset *token.FileSet, file *ast.File) {
	if ast.IsGenerated(file) {
		return
	}
	imports := fileImports(file)
	for _, decl := range file.Decls {
		lines, builds := fset.Position(decl.End()).Line-fset.Position(decl.Pos()).Line+1, commandBuilds(decl, imports)
		fn, ok := decl.(*ast.FuncDecl)
		if !ok {
			if builds > 0 {
				s.addCode(lines, builds, true)
			}
			continue
		}
		if fn.Body == nil {
			continue
		}
		runs := fn.Recv != nil && runsCommand(fn.Name.Name, astSignature(fn.Type))
		if runs {
			s.Runs++
		}
		s.addCode(lines, builds, runs || slices.ContainsFunc(fn.Type.Params.List, func(p *ast.Field) bool {
			return isCommandParam(importedName(unstar(p.Type), imports))
		}))
	}
}

func commandBuilds(root ast.Node, imports map[string]string) int {
	builds := 0
	ast.Inspect(root, func(n ast.Node) bool {
		switch v := n.(type) {
		case *ast.CompositeLit:
			if isCommandValue(importedName(v.Type, imports)) {
				builds++
			}
		case *ast.CallExpr:
			if buildsProgram(importedName(v.Fun, imports)) {
				builds++
			}
		}
		return true
	})
	return builds
}

// runsCommand reports a Run(args []string) int method.
func runsCommand(name string, sig goSignature) bool {
	return name == funcRun && len(sig.params) == 1 && sig.params[0].strings &&
		len(sig.results) > 0 && sig.results[0] == goTypeShape{name: "int"}
}
