# Arquitetura

```
 CI do projeto (GitHub / GitLab / Azure)                       painel central (Docker)
 ┌──────────────────────────────────────────┐   eqa enviar    ┌───────────────────────────┐
 │ dotnet test / go test / playwright / ... │ ── tar.gz ───▶  │ eqa servir  (API Go)      │
 │   └▶ eqa importar  ──┐                   │   + token       │   confere corrente+hashes │
 │ eqa api spec.json ───┼▶ .qa/ (registro)  │                 │   recalcula, nunca confia │
 │ eqa plano / achado ──┘        │          │                 │ web  (Next 16 / React 19) │
 │                eqa portao ◀───┘          │                 │   token só no servidor    │
 │   0 aprovado · 1 barrado · 2 erro        │                 └───────────────────────────┘
 └──────────────────────────────────────────┘
```

## Princípios

1. **O código garante, o texto orienta.** Toda regra que dá credibilidade ao resultado (evidência, triagem,
   rastreabilidade, números) está no `eqa` e é conferida de novo pela auditoria e pelo painel.
2. **Registro só de acréscimo, encadeado.** `.qa/rodadas/<id>/eventos.jsonl`: cada linha tem o SHA-256 da
   anterior. Alterar, apagar ou reordenar uma linha aparece na auditoria com o número do evento. O estado é
   sempre *derivado* (replay), nunca gravado.
3. **IDs na reconstrução.** `REQ-001`, `CEN-001`, `EXE-001`... são atribuídos pela ordem dos eventos, então
   vários processos gravando ao mesmo tempo (jobs, agentes) não disputam numeração. Itens repetidos (mesma
   impressão de conteúdo) são ignorados: repetir um comando é seguro.
4. **Cofre endereçado por conteúdo.** `.qa/evidencias/ab/abcdef….ext`: o hash é o nome, o arquivo fica
   somente leitura e a auditoria recalcula.
5. **Uma fonte de números.** `nucleo.Calcular` produz tudo. Relatório, portão, API e painel só formatam isso.
   `eqa auditar --publicado metrics.json` prova que um relatório publicado não foi editado.
6. **Zero dependências em Go.** Só a biblioteca padrão: o binário sobe em milissegundos (bom para ganchos) e a
   cadeia de suprimentos é mínima.

## Regras de domínio

| Regra | Onde |
|---|---|
| `passou`/`falhou` só com evidência guardada; `bloqueado`/`pulado` só com motivo | `nucleo.RegistrarExecucao` |
| Status do cenário = **pior** última execução entre configurações (Firefox falhou não some porque Chromium passou) | `Estado.Situacao` |
| Defeito exige execução `falhou` com evidência, esperado × obtido e severidade **e** prioridade justificadas separadamente | `nucleo.RegistrarAchado` |
| Risco/ambiente exigem a execução que mostra a condição; dúvida e melhoria são livres | idem |
| Segurança graduada pelo que foi demonstrado: suspeita → exposição → vulnerabilidade | `Achado.ClasseSeguranca` |
| Requisito de "não deve acontecer" provado por um só caminho/configuração gera aviso | `nucleo.Calcular` |
| Serviço inacessível no runner de API é `bloqueado`, nunca `falhou` | `api.Runner` |
| Runner de API só fala com ambiente `Permitido=sim`; métodos de escrita só onde `PermiteEscrita=sim`; valores de `{{env.X}}` são mascarados na evidência | `api.Runner`, `config.AutorizarURL` |
| Falha sem achado classificado barra o portão (ou avisa, por política) | `portao.Avaliar` |

## Pacotes

| Pacote | Responsabilidade |
|---|---|
| `internal/registro` | livro de eventos encadeado, trava entre processos |
| `internal/nucleo` | domínio, cofre, regras, métricas, auditoria |
| `internal/portao` | política do `[Portao]` → aprovado/barrado com motivos |
| `internal/ci` | detecção GitHub/GitLab/Azure e formatos de saída |
| `internal/importar` | TRX, JUnit, `go test -json`, Playwright JSON |
| `internal/api` | runner HTTP declarativo e JSONPath |
| `internal/relatorio` | HTML autocontido, Markdown, `metrics.json` |
| `internal/painel` | API do painel, recebimento auditado, `eqa enviar` |
| `internal/gancho` | hooks PreToolUse e Stop do Claude Code |
| `web/` | painel Next.js (server components; o token não vai ao navegador) |

## Por que não Redis nem banco

O registro encadeado em disco já é a fonte da verdade e a prova de integridade; um banco seria uma segunda
cópia para manter em sincronia. O painel reconstrói o estado a cada leitura (milissegundos para centenas de
rodadas). Se o volume crescer (milhares de rodadas por projeto), o caminho natural é um cache de *resumos* por
cabeça de registro, que pode ficar em Redis sem mudar nada no formato.
