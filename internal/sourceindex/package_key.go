package sourceindex

import "strings"

// SplitPackageKey returns the language prefix and folder path.
func SplitPackageKey(key string) (lang, path string) {
	key = normalizePath(key)
	for _, candidate := range []string{LangGo, LangPython, LangTypeScript} {
		prefix := candidate + ":"
		if strings.HasPrefix(key, prefix) {
			return candidate, strings.TrimPrefix(key, prefix)
		}
	}
	return "", key
}

// PackageKey is the harvest map key: language plus repo-relative folder path.
func PackageKey(ev PackageEvidence) string {
	lang := strings.TrimSpace(ev.Language)
	if lang == "" {
		lang = LangGo
	}
	return lang + ":" + normalizePath(ev.Path)
}

// WithLanguageKeys copies idx and graph so each package is keyed by PackageKey.
func WithLanguageKeys(idx Index, graph map[string][]string) (Index, map[string][]string) {
	out := Index{Packages: map[string]PackageEvidence{}}
	oldToNew := map[string]string{}
	for old, ev := range idx.Packages {
		k := PackageKey(ev)
		out.Packages[k] = ev
		oldToNew[old] = k
		oldToNew[normalizePath(ev.Path)] = k
	}
	for k, ev := range out.Packages {
		if len(ev.ImportUses) == 0 {
			continue
		}
		uses := make(map[string]ImportUse, len(ev.ImportUses))
		for to, use := range ev.ImportUses {
			uses[remapLanguageKey(to, oldToNew)] = use
		}
		ev.ImportUses = uses
		out.Packages[k] = ev
	}
	outGraph := map[string][]string{}
	for from, tos := range graph {
		nf := remapLanguageKey(from, oldToNew)
		seen := map[string]struct{}{}
		var next []string
		for _, to := range tos {
			nt := remapLanguageKey(to, oldToNew)
			if _, dup := seen[nt]; dup {
				continue
			}
			seen[nt] = struct{}{}
			next = append(next, nt)
		}
		switch {
		case len(next) > 0:
			outGraph[nf] = next
		case len(out.Packages[nf].FrameworkUses) > 0:
			// A package whose only imports are frameworks keeps its entry,
			// so the assembly graph can draw its framework edges.
			outGraph[nf] = nil
		}
	}
	return out, outGraph
}

func remapLanguageKey(old string, oldToNew map[string]string) string {
	if n, ok := oldToNew[old]; ok {
		return n
	}
	norm := normalizePath(strings.TrimPrefix(old, "./"))
	if n, ok := oldToNew[norm]; ok {
		return n
	}
	return old
}
