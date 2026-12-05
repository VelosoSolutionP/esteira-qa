package api

import (
	"strconv"
	"strings"
)

// Caminho resolve um subconjunto de JSONPath: $, .campo, ["campo"], [n], [-1] e .length/.tamanho no fim.
func Caminho(doc any, expr string) (any, bool) {
	if !strings.HasPrefix(expr, "$") {
		return nil, false
	}
	cur := doc
	resto := expr[1:]
	for resto != "" {
		switch {
		case strings.HasPrefix(resto, "."):
			resto = resto[1:]
			fim := strings.IndexAny(resto, ".[")
			if fim < 0 {
				fim = len(resto)
			}
			nome := resto[:fim]
			resto = resto[fim:]
			if (nome == "length" || nome == "tamanho") && resto == "" {
				switch c := cur.(type) {
				case []any:
					return float64(len(c)), true
				case string:
					return float64(len([]rune(c))), true
				case map[string]any:
					if v, ok := c[nome]; ok {
						return v, true
					}
					return float64(len(c)), true
				}
				return nil, false
			}
			m, ok := cur.(map[string]any)
			if !ok {
				return nil, false
			}
			if cur, ok = m[nome]; !ok {
				return nil, false
			}
		case strings.HasPrefix(resto, "["):
			fim := strings.Index(resto, "]")
			if fim < 0 {
				return nil, false
			}
			dentro := resto[1:fim]
			resto = resto[fim+1:]
			if len(dentro) >= 2 && (dentro[0] == '"' || dentro[0] == '\'') {
				m, ok := cur.(map[string]any)
				if !ok {
					return nil, false
				}
				if cur, ok = m[dentro[1:len(dentro)-1]]; !ok {
					return nil, false
				}
				continue
			}
			i, err := strconv.Atoi(dentro)
			a, ok := cur.([]any)
			if err != nil || !ok {
				return nil, false
			}
			if i < 0 {
				i += len(a)
			}
			if i < 0 || i >= len(a) {
				return nil, false
			}
			cur = a[i]
		default:
			return nil, false
		}
	}
	return cur, true
}
