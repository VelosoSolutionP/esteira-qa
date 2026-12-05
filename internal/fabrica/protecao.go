package fabrica

import (
	"fmt"
	"strings"

	"github.com/VelosoSolutionP/esteira-qa/internal/github"
)

// Mesmo modelo do aplicar-esteira.py do proibido-entrada:
//
//	esteira-<amb>  PR obrigatório + check esteira-ok (admin do repositório pode passar por cima;
//	               o GitHub registra quem fez)
//	historico      ninguém, nem admin, faz force push nem apaga as branches dos ambientes
var admin = map[string]any{"actor_id": 5, "actor_type": "RepositoryRole", "bypass_mode": "always"}

type Passo struct {
	Acao string `json:"acao"`
	Alvo string `json:"alvo"`
}

func Proteger(gh *github.Cliente, repo string, ambientes []string) ([]Passo, error) {
	r, err := gh.Repo(repo)
	if err != nil {
		return nil, err
	}
	if !r.Permissoes.Admin {
		return nil, fmt.Errorf("sua conta não é admin de %s: peça a quem é admin para ativar a proteção", repo)
	}
	var passos []Passo
	// ambientes que faltam nascem da branch padrão
	for _, amb := range ambientes {
		criou, err := gh.CriarBranchSeFaltar(repo, amb, r.BranchPadrao)
		if err != nil {
			return passos, fmt.Errorf("criar branch %s: %w", amb, err)
		}
		if criou {
			passos = append(passos, Passo{"branch criada", amb})
		}
	}
	ref := func(bs ...string) map[string]any {
		inc := make([]string, 0, len(bs))
		for _, b := range bs {
			inc = append(inc, "refs/heads/"+b)
		}
		return map[string]any{"ref_name": map[string]any{"include": inc, "exclude": []string{}}}
	}
	desejados := map[string]map[string]any{
		"historico": {"target": "branch", "enforcement": "active", "bypass_actors": []any{},
			"conditions": ref(ambientes...),
			"rules":      []any{map[string]any{"type": "non_fast_forward"}, map[string]any{"type": "deletion"}}},
	}
	for _, amb := range ambientes {
		desejados["esteira-"+amb] = map[string]any{
			"target": "branch", "enforcement": "active", "bypass_actors": []any{admin}, "conditions": ref(amb),
			"rules": []any{
				map[string]any{"type": "pull_request", "parameters": map[string]any{
					"required_approving_review_count": 0, "dismiss_stale_reviews_on_push": true,
					"require_code_owner_review": false, "require_last_push_approval": false,
					"required_review_thread_resolution": true}},
				map[string]any{"type": "required_status_checks", "parameters": map[string]any{
					"strict_required_status_checks_policy": false,
					"required_status_checks":               []any{map[string]any{"context": "esteira-ok"}}}},
			}}
	}
	existentes := map[string]int{}
	rs, err := gh.Rulesets(repo)
	if err != nil {
		return passos, err
	}
	for _, x := range rs {
		if x.Nome == "historico" || strings.HasPrefix(x.Nome, "esteira-") {
			existentes[x.Nome] = x.ID
		}
	}
	for _, nome := range append([]string{"historico"}, prefixar("esteira-", ambientes)...) {
		corpo := desejados[nome]
		corpo["name"] = nome
		id := existentes[nome]
		if err := gh.GravarRuleset(repo, id, corpo); err != nil {
			return passos, fmt.Errorf("regra %s: %w", nome, err)
		}
		if id > 0 {
			passos = append(passos, Passo{"regra atualizada", nome})
		} else {
			passos = append(passos, Passo{"regra criada", nome})
		}
	}
	return passos, nil
}

func prefixar(p string, xs []string) []string {
	out := make([]string, len(xs))
	for i, x := range xs {
		out[i] = p + x
	}
	return out
}
