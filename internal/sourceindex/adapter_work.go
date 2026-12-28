package sourceindex

import (
	"go/ast"
	"go/token"
	"strconv"
	"strings"
)

// AdapterSigns counts what a Go package's hand-written code does to reach
// another system. An import of net/http and a New function are not among them:
// shared code has those too.
type AdapterSigns struct {
	// Sends counts HTTP requests built or sent, and RoundTrip methods.
	Sends int `json:"sends,omitempty"`
	// Opens counts connections opened to a database, a queue or a gRPC server.
	Opens int `json:"opens,omitempty"`
	// Queries counts database statements run.
	Queries int `json:"queries,omitempty"`
	// Clients counts clients built by calling another package's New...Client.
	Clients int `json:"clients,omitempty"`
	// HTTPClients counts mentions of http.Client and http.DefaultClient.
	HTTPClients int `json:"httpClients,omitempty"`
	// SDK counts uses of a package whose path names it an SDK.
	SDK int `json:"sdk,omitempty"`
	// CLI counts uses of a command-line library.
	CLI int `json:"cli,omitempty"`
	// CallLines and FuncLines size the functions that reach out against all
	// functions.
	CallLines int `json:"callLines,omitempty"`
	FuncLines int `json:"funcLines,omitempty"`
}

// adapterCall says what to do with a Go package whose exports and imports look
// like an adapter's.
type adapterCall int

const (
	adapterNo    adapterCall = iota // nothing in it reaches another system
	adapterDoubt                    // a trace of reaching out, too weak to decide
	adapterYes                      // reaching another system is part of its work
)

// adapterMinShare is the smallest part of a package's function lines, as one
// in so many, that must sit in functions that reach out.
const adapterMinShare = 25

func (s *AdapterSigns) calls() int { return s.Sends + s.Opens + s.Queries + s.Clients }

// judgeAdapter decides whether a package that looks like an adapter is one. A
// nil receiver means the package's bodies were not read, so its label stands.
//
// The rule was fixed on some of 32 open-source Go projects and tried on the
// rest: of 22 packages it kept there, reviewers read 16 as adapters, and of
// 24 it dropped, 4.
func (s *AdapterSigns) judgeAdapter() adapterCall {
	switch {
	case s == nil, s.calls() > 0 && s.CallLines*adapterMinShare >= s.FuncLines && s.CLI == 0:
		return adapterYes
	case s.calls() > 0, s.HTTPClients > 0, s.SDK > 0:
		return adapterDoubt
	default:
		return adapterNo
	}
}

// evidence lists the traces found.
func (s *AdapterSigns) evidence() []string {
	if s == nil {
		return nil
	}
	var out []string
	for _, sign := range []struct {
		name  string
		count int
	}{
		{"calls_out", s.calls()},
		{"mentions_http_client", s.HTTPClients},
		{"uses_sdk", s.SDK},
	} {
		if sign.count > 0 {
			out = append(out, sign.name+":"+strconv.Itoa(sign.count))
		}
	}
	return out
}

// add reads one file. Generated files are skipped: a stub offers a client, and
// only its caller uses it.
func (s *AdapterSigns) add(fset *token.FileSet, file *ast.File) {
	if ast.IsGenerated(file) {
		return
	}
	imports := fileImports(file)
	ast.Inspect(file, func(n ast.Node) bool {
		if sel, ok := n.(*ast.SelectorExpr); ok {
			s.addUse(importedName(sel, imports))
		}
		return true
	})
	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Body == nil {
			continue
		}
		lines := fset.Position(fn.End()).Line - fset.Position(fn.Pos()).Line + 1
		s.FuncLines += lines
		if fn.Recv != nil && fn.Name.Name == "RoundTrip" {
			s.Sends++
		}
		before := s.calls()
		ast.Inspect(fn.Body, func(n ast.Node) bool {
			if call, ok := n.(*ast.CallExpr); ok {
				s.addCall(call, imports)
			}
			return true
		})
		if s.calls() > before {
			s.CallLines += lines
		}
	}
}

func (s *AdapterSigns) addUse(from, name string) {
	lower := strings.ToLower(from)
	switch {
	case from == goHTTPImport:
		if name == goClientType || name == "Default"+goClientType {
			s.HTTPClients++
		}
	case strings.Contains(from, "spf13/cobra"), strings.Contains(from, "urfave/cli"), strings.Contains(from, "alecthomas/kingpin"):
		s.CLI++
	case strings.Contains(lower, "plugin"), strings.Contains(lower, "opentelemetry"):
		// Their SDKs extend the program or report on it.
	case strings.Contains(lower, "-sdk"), strings.Contains(lower, "sdk-"):
		s.SDK++
	}
}

func (s *AdapterSigns) addCall(call *ast.CallExpr, imports map[string]string) {
	from, name := importedName(call.Fun, imports)
	if from != "" {
		s.addPackageCall(from, name)
		return
	}
	if sel, ok := call.Fun.(*ast.SelectorExpr); ok {
		s.addMethodCall(sel.Sel.Name, len(call.Args), func() bool { return isOnceDo(sel, call.Args[0]) })
	}
}

// addPackageCall counts a call to a function of an imported package.
func (s *AdapterSigns) addPackageCall(from, name string) {
	switch {
	case from == goHTTPImport && isHTTPSend(name):
		s.Sends++
	case opensConnection(from, name):
		s.Opens++
	case strings.HasPrefix(name, "New") && strings.HasSuffix(name, goClientType):
		s.Clients++
	}
}

// addMethodCall counts a call through a value. The onceDo check tells whether
// a Do with one argument is sync.Once's.
func (s *AdapterSigns) addMethodCall(name string, args int, onceDo func() bool) {
	switch name {
	case "Do":
		if args == 1 && !onceDo() {
			s.Sends++
		}
	case "QueryContext", "ExecContext", "QueryRowContext", "QueryRow", "BeginTx":
		s.Queries++
	case "Query", "Exec":
		// url.URL has a Query method without arguments.
		if args > 0 {
			s.Queries++
		}
	}
}

func isHTTPSend(name string) bool {
	switch name {
	case "NewRequest", "NewRequestWithContext", "Get", "Post", "PostForm", "Head":
		return true
	}
	return false
}

func opensConnection(from, name string) bool {
	switch {
	case from == "database/sql":
		return name == "Open" || name == "OpenDB"
	case strings.HasPrefix(from, "google.golang.org/grpc"):
		return name == "Dial" || name == "DialContext" || name == "NewClient"
	case isExternalDriverImport(from):
		return strings.HasPrefix(name, "New") || strings.HasPrefix(name, "Connect") || strings.HasPrefix(name, "Open")
	}
	return false
}

// isOnceDo tells sync.Once's Do from an HTTP client's.
func isOnceDo(sel *ast.SelectorExpr, arg ast.Expr) bool {
	if _, ok := arg.(*ast.FuncLit); ok {
		return true
	}
	name := ""
	switch x := sel.X.(type) {
	case *ast.Ident:
		name = x.Name
	case *ast.SelectorExpr:
		name = x.Sel.Name
	}
	return isOnceName(name)
}

func isOnceName(name string) bool { return strings.Contains(strings.ToLower(name), "once") }
