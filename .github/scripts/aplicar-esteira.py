#!/usr/bin/env python3
"""Aplica .github/esteira.yml no GitHub como rulesets. Rode como admin do repositório:
    python3 .github/scripts/aplicar-esteira.py [dono/repositorio]   (sem argumento: o repositório da pasta atual)

Por ambiente (dev, hml, main):
  esteira-<amb>    PR obrigatório + check esteira-ok. Exceção (dono/diretoria) pode passar por cima; a auditoria registra.
  liberacao-<amb>  só quando liberacao = devops: ninguém além do DevOps (e exceção) atualiza a branch, nem pelo botão de merge.
Sempre:
  historico        ninguém, nem a exceção, faz force push ou apaga dev, hml, main e auditoria.
"""
import json, subprocess, sys, yaml

AMBIENTES = ["dev", "hml", "main"]
ADMIN = {"actor_id": 5, "actor_type": "RepositoryRole", "bypass_mode": "always"}


def gh(*args, entrada=None):
    r = subprocess.run(["gh", "api", *args], input=json.dumps(entrada) if entrada else None, capture_output=True, text=True)
    if r.returncode != 0:
        raise SystemExit(f"gh api {' '.join(args)}: {r.stderr.strip() or r.stdout.strip()}")
    return json.loads(r.stdout) if r.stdout.strip() else None


def main():
    cfg = yaml.safe_load(open(".github/esteira.yml"))
    repo = sys.argv[1] if len(sys.argv) > 1 else subprocess.run(
        ["gh", "repo", "view", "--json", "nameWithOwner", "-q", ".nameWithOwner"],
        capture_output=True, text=True, check=True).stdout.strip()
    print(f"repositório: {repo}")
    dono = gh(f"repos/{repo}")["owner"]
    org = dono["type"] == "Organization"

    def time(chave):
        slug = (cfg.get("times") or {}).get(chave)
        if not org or not slug:
            return [ADMIN]  # conta pessoal: o dono (admin) faz o papel
        t = gh(f"orgs/{dono['login']}/teams/{slug}")
        return [{"actor_id": t["id"], "actor_type": "Team", "bypass_mode": "always"}]

    excecao, devops = time("excecao"), time("devops")

    def ref(*bs):
        return {"ref_name": {"include": [f"refs/heads/{b}" for b in bs], "exclude": []}}

    desejados = {"historico": {
        "target": "branch", "enforcement": "active", "bypass_actors": [],
        "conditions": ref(*AMBIENTES, "auditoria"),
        "rules": [{"type": "non_fast_forward"}, {"type": "deletion"}]}}
    for amb in AMBIENTES:
        nivel = (cfg.get("liberacao") or {}).get(amb, "todos")
        if nivel not in ("todos", "devops"):
            raise SystemExit(f"liberacao.{amb} = {nivel!r}: use todos ou devops.")
        desejados[f"esteira-{amb}"] = {
            "target": "branch", "enforcement": "active", "bypass_actors": excecao, "conditions": ref(amb),
            "rules": [
                {"type": "pull_request", "parameters": {
                    "required_approving_review_count": 0, "dismiss_stale_reviews_on_push": True,
                    "require_code_owner_review": False, "require_last_push_approval": False,
                    "required_review_thread_resolution": True}},
                {"type": "required_status_checks", "parameters": {
                    "strict_required_status_checks_policy": False,
                    "required_status_checks": [{"context": "esteira-ok"}]}},
            ]}
        if nivel == "devops":
            desejados[f"liberacao-{amb}"] = {
                "target": "branch", "enforcement": "active", "conditions": ref(amb),
                "bypass_actors": devops + [a for a in excecao if a not in devops],
                "rules": [{"type": "update", "parameters": {"update_allows_fetch_and_merge": False}}]}

    existentes = {r["name"]: r["id"] for r in gh(f"repos/{repo}/rulesets")
                  if r["name"] == "historico" or r["name"].startswith(("esteira-", "liberacao-"))}
    for nome, corpo in desejados.items():
        corpo = {"name": nome, **corpo}
        if nome in existentes:
            gh("-X", "PUT", f"repos/{repo}/rulesets/{existentes.pop(nome)}", "--input", "-", entrada=corpo)
            print(f"atualizado  {nome}")
        else:
            gh("-X", "POST", f"repos/{repo}/rulesets", "--input", "-", entrada=corpo)
            print(f"criado      {nome}")
    for nome, i in existentes.items():  # ambiente voltou para "todos"
        gh("-X", "DELETE", f"repos/{repo}/rulesets/{i}")
        print(f"removido    {nome}")

    # Proteção clássica antiga sai: ela não aceita exceção auditada (ou trava o dono, ou libera todo admin).
    for amb in AMBIENTES:
        r = subprocess.run(["gh", "api", "-X", "DELETE", f"repos/{repo}/branches/{amb}/protection"], capture_output=True, text=True)
        if r.returncode == 0:
            print(f"proteção clássica removida de {amb} (substituída pelos rulesets)")


if __name__ == "__main__":
    sys.exit(main())
