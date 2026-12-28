package sourceindex

import (
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/behaviorengineering/typology/internal/meaning"
)

// ConfigSigns counts what a Go package's hand-written code does with settings.
// A function named Load is not among them: test cases, plugins and saved
// records are loaded too.
type ConfigSigns struct {
	// Reads counts the places that take settings from outside: the environment,
	// flags, a settings library, or a file whose text the package decodes.
	Reads int `json:"reads,omitempty"`
	// SettingsLines and FuncLines size the functions that read settings, or
	// take or return a settings type, against all functions.
	SettingsLines int `json:"settingsLines,omitempty"`
	FuncLines     int `json:"funcLines,omitempty"`
}

// configCall says what to do with a Go package that looks like settings.
type configCall int

const (
	configNo    configCall = iota // it reads no settings
	configDoubt                   // it reads some, in the smaller part of its code
	configYes                     // settings are most of its work
)

// judgeConfig decides whether a Go package is an application's settings. It
// must not be called on a nil receiver, which means the bodies were not read.
//
// The rule was tried on 32 open-source Go projects: reviewers read all 34
// packages that had the label. The 6 it keeps are settings, and none of the 21
// it drops is.
func (s *ConfigSigns) judgeConfig() configCall {
	switch {
	case s.Reads == 0:
		return configNo
	case s.SettingsLines*2 >= s.FuncLines:
		return configYes
	default:
		return configDoubt
	}
}

func (s *ConfigSigns) evidence() []string {
	if s == nil || s.Reads == 0 {
		return nil
	}
	return []string{"reads_settings:" + strconv.Itoa(s.Reads)}
}

// settleConfig is the config role for a package that looks like settings. A
// doubtful one is published as unknown, so no cable is judged on it.
func settleConfig(path string, ev PackageEvidence) RoleNode {
	node := RoleNode{
		Path: path, Role: RoleConfig, Confidence: confidenceStage1,
		Evidence: configEvidence(ev), InspectedStage: 1,
	}
	if ev.ConfigSigns != nil && ev.ConfigSigns.judgeConfig() == configDoubt {
		node.Role, node.CandidateRole, node.Confidence = RoleUnknown, RoleConfig, confidenceConflict
	}
	return node
}

// goSettingsLibraries are parts of the import paths of libraries that fill a
// program's settings from files, flags or the environment.
var goSettingsLibraries = []string{
	"spf13/viper", "ory/viper", "ory/x/configx", "knadh/koanf", "envconfig", "caarlos0/env", "gopkg.in/ini.", "go-ini/ini",
	"ilyakaznacheev/cleanenv", "joho/godotenv", "cristalhq/aconfig", "traefik/paerser/", "creasty/defaults", "mcuadros/go-defaults",
}

// goTextDecoders are parts of the import paths of libraries that decode text.
// Their use alone is no sign of settings.
var goTextDecoders = []string{"encoding/json", "yaml", "toml", "hashicorp/hcl", "mapstructure"}

func importsAny(from string, libraries []string) bool {
	return from != "" && slices.ContainsFunc(libraries, func(lib string) bool { return strings.Contains(from, lib) })
}

// goFlagImport is the standard library's flag package.
const goFlagImport = "flag"

func isFlagLibrary(from string) bool { return from == goFlagImport || from == "github.com/spf13/pflag" }

var (
	decodesText = regexp.MustCompile(`^(Unmarshal|Decode|WeakDecode|NewDecoder|Parse|Load)`)
	settingsTag = regexp.MustCompile(`\b(yaml|toml|mapstructure|env|envconfig|envDefault|envPrefix|koanf|ini|hcl|conf|long|cli|flag):"`)
)

// configFunc is one function, as far as settings go.
type configFunc struct {
	lines int
	// reads counts settings taken from the environment, flags or a library.
	reads int
	// outright reports a read that makes the function settings code by itself:
	// one from the environment or a settings library.
	outright       bool
	files, decodes bool
	handles        []string        // local types it takes or returns
	mentions       map[string]bool // names used in it that may be local types
}

// fills reports a function that can fill one of the package's own records from
// outside.
func (f *configFunc) fills() bool { return f.reads > 0 || f.files && f.decodes }

// configShapes collects one Go package's records and functions. Which records
// are settings is known only when every file has been read.
type configShapes struct {
	fields map[string][]string // record -> the types of its fields
	tagged map[string]bool     // records with a settings tag on a field
	funcs  []configFunc
}

func newConfigShapes() *configShapes {
	return &configShapes{fields: map[string][]string{}, tagged: map[string]bool{}}
}

// add reads one file. Generated files are skipped.
func (s *configShapes) add(f *meaning.File) {
	if f.Generated {
		return
	}
	for _, decl := range f.Decls {
		meaning.Walk(decl, func(n meaning.Node) bool {
			if def, ok := n.(*meaning.TypeDef); ok {
				s.addRecord(def)
			}
			return true
		})
		if fn, ok := decl.(*meaning.Func); ok && fn.Body != nil {
			s.funcs = append(s.funcs, readConfigFunc(fn))
		}
	}
}

func (s *configShapes) addRecord(def *meaning.TypeDef) {
	t, ok := def.Type.(*meaning.Type)
	if !ok || t.Form != meaning.FormRecord {
		return
	}
	s.fields[def.Name] = []string{}
	for _, part := range t.Inner {
		field, ok := part.(*meaning.Field)
		if !ok {
			continue
		}
		s.fields[def.Name] = append(s.fields[def.Name], treeLocalType(field.Type))
		if field.Tag != nil && settingsTag.MatchString(field.Tag.Value) {
			s.tagged[def.Name] = true
		}
	}
}

func readConfigFunc(fn *meaning.Func) configFunc {
	out := configFunc{lines: fn.Lines(), mentions: map[string]bool{}}
	params := append(slices.Clone(fn.Params), fn.Results...)
	if fn.Receiver != nil {
		params = append(params, fn.Receiver)
	}
	for _, p := range params {
		if p.Rest {
			continue
		}
		out.handles = append(out.handles, treeLocalType(p.Type))
		if from, name := treePlainImported(treeDeref(p.Type)); isFlagLibrary(from) && name == "FlagSet" {
			out.reads++
		}
	}
	meaning.Walk(fn, func(n meaning.Node) bool {
		switch v := n.(type) {
		case *meaning.Type:
			if v.Form == meaning.FormNamed && v.Package == nil {
				out.mentions[v.Name] = true
			}
		case *meaning.Name:
			out.mentions[v.Text] = true
		case *meaning.Call:
			out.addCall(treeImported(v.Callee))
		}
		return true
	})
	return out
}

func (f *configFunc) addCall(from, name string) {
	switch {
	case from == "os":
		switch name {
		case "Getenv", "LookupEnv", "Environ", "ExpandEnv":
			f.reads++
			f.outright = true
		case "ReadFile", "Open", "OpenFile":
			f.files = true
		}
	case importsAny(from, goSettingsLibraries):
		f.reads++
		f.outright = true
	case isFlagLibrary(from):
		if name != "NewFlagSet" && name != "Args" {
			f.reads++
		}
	case importsAny(from, goTextDecoders):
		f.decodes = f.decodes || decodesText.MatchString(name)
	}
}

// treeLocalType names the package's own type behind a pointer, a list or a
// map's values, or returns "".
func treeLocalType(n meaning.Node) string {
	for {
		t, ok := n.(*meaning.Type)
		switch {
		case !ok:
			return ""
		case t.Form == meaning.FormNamed && t.Package == nil:
			return t.Name
		case (t.Form == meaning.FormPointer || t.Form == meaning.FormList || t.Form == meaning.FormMap) && len(t.Inner) > 0:
			n = t.Inner[len(t.Inner)-1]
		default:
			return ""
		}
	}
}

func (s *configShapes) result() *ConfigSigns {
	out := &ConfigSigns{}
	files, decodes := false, false
	for i := range s.funcs {
		out.Reads += s.funcs[i].reads
		out.FuncLines += s.funcs[i].lines
		files, decodes = files || s.funcs[i].files, decodes || s.funcs[i].decodes
	}
	if files && decodes {
		out.Reads++
	}
	settings := s.settings()
	for i := range s.funcs {
		fn := &s.funcs[i]
		if fn.outright || fn.fills() && s.fillsRecord(fn) || slices.ContainsFunc(fn.handles, func(t string) bool { return settings[t] }) {
			out.SettingsLines += fn.lines
		}
	}
	return out
}

func (s *configShapes) fillsRecord(fn *configFunc) bool {
	for name := range fn.mentions {
		if _, ok := s.fields[name]; ok {
			return true
		}
	}
	return false
}

// settings are the records with settings tags, those used by a function that
// can fill them from outside, and the records held in their fields.
func (s *configShapes) settings() map[string]bool {
	found := map[string]bool{}
	var mark func(name string)
	mark = func(name string) {
		if _, ok := s.fields[name]; !ok || found[name] {
			return
		}
		found[name] = true
		for _, held := range s.fields[name] {
			mark(held)
		}
	}
	for name := range s.tagged {
		mark(name)
	}
	for i := range s.funcs {
		if s.funcs[i].fills() {
			for name := range s.funcs[i].mentions {
				mark(name)
			}
		}
	}
	return found
}
