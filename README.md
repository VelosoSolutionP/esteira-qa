# Esteira QA (`eqa`)

**Portão de qualidade com evidência para a esteira.** Um binário único em Go, sem runtime, que transforma os
testes que o projeto já roda (TRX do `dotnet test`, JUnit, `go test -json`, Playwright) e testes de API
declarativos em uma **decisão auditável**: aprovado ou barrado, com o porquê e a prova de cada resultado.

Ele fica ao lado do `pe esteira conferir`. O `pe` decide **se** o código pode subir de ambiente. O `eqa`
decide se o código está **bom o bastante**. Os dois seguem o mesmo contrato:

| Saída | Significado |
|---|---|
| `0` | aprovado |
| `1` | barrado (com os motivos e os itens) |
| `2` | erro da ferramenta |

Formatos de saída: `github` (anotações no PR e resumo do job), `gitlab` (seção recolhível), `azure`
(`##vso`), `texto` e `json`. O `auto` detecta a plataforma.

## O que ele garante (por código, não por instrução)

- **Sem evidência, não há resultado.** `passou`/`falhou` só com arquivo guardado e com hash. `bloqueado` e
  `pulado` só com motivo.
- **O registro não pode ser editado em silêncio.** Cada rodada é um livro de eventos só de acréscimo,
  encadeado por SHA-256. Se alguém troca um `falhou` por `passou` no arquivo, a auditoria acusa o evento
  exato, o portão barra e o painel recusa a rodada.
- **Falha não some.** O status do cenário é a *pior* última execução entre as configurações: uma falha no
  Firefox não desaparece porque o Chromium passou. Uma falha sem classificação (defeito, ambiente, dúvida...)
  barra o portão.
- **Defeito é coisa séria.** Exige execução com falha comprovada, esperado × obtido e severidade **e**
  prioridade justificadas separadamente.
- **Os números têm uma fonte só.** Relatório, portão, API e painel formatam o mesmo cálculo, e
  `eqa auditar --publicado metrics.json` prova que um relatório não foi retocado.
- **Os ambientes são autorizados.** O runner de API só fala com ambientes `Permitido=sim` e só usa
  POST/PUT/PATCH/DELETE onde há `PermiteEscrita=sim`. Valores de `{{env.X}}` nunca vão para a evidência.

## Começo rápido

```bash
go install github.com/VelosoSolutionP/esteira-qa/cmd/eqa@latest    # ou baixe o binário da página de releases

eqa iniciar --projeto minha-app        # cria qa.ini (ambientes + política do portão) e .qa/
eqa rodada nova                        # na CI, título/branch/commit vêm sozinhos

dotnet test --logger trx               # ou: xUnit v3 → dotnet run --project tests/X -- -result-trx t.trx
eqa importar trx TestResults/*.trx --config linux-x64

eqa portao --relatorio qa-relatorio    # 0 / 1 / 2 + relatório HTML autocontido
```

Sem plano nenhum, cada teste vira um cenário de regressão e o portão já funciona. Com um plano, o `eqa`
passa a medir também o que **falta**: requisito sem cenário, cenário manual não executado, risco alto sem
teste.

```bash
eqa plano qa/plano.json                # requisitos, riscos e cenários; "chave" liga ao teste automatizado
eqa api qa/api/*.json                  # runner HTTP declarativo
eqa executar --cenario CEN-003 --status passou --evidencia print.png --notas "conta sem time devops"
eqa achado --tipo defeito --titulo "Login quebra no Firefox" --execucao EXE-005 \
  --severidade alta --prioridade P1 \
  --just-severidade "fluxo principal indisponível para um grupo" \
  --just-prioridade "Firefox é 18% do tráfego" \
  --esperado "painel visível" --obtido "elemento oculto"
eqa rodada status                      # o que falta, para retomar de onde parou
```

Exemplos completos: [`exemplos/plano.json`](exemplos/plano.json) (usa testes reais do `proibido-entrada`) e
[`exemplos/api/pedidos.api.json`](exemplos/api/pedidos.api.json).

## Na esteira

| Plataforma | Exemplo |
|---|---|
| GitHub Actions | [`exemplos/github-actions.yml`](exemplos/github-actions.yml) |
| GitLab CI | [`exemplos/gitlab-ci.yml`](exemplos/gitlab-ci.yml) (com `eqa exportar junit` para a aba Tests do MR) |
| Azure Pipelines | [`exemplos/azure-pipelines.yml`](exemplos/azure-pipelines.yml) |

A própria CI deste repositório usa o `eqa` como portão sobre os testes dele mesmo
([`.github/workflows/ci.yml`](.github/workflows/ci.yml)).

### `qa.ini` (mesmo costume do `PE.ini`)

```ini
[Projeto]
Nome=minha-app

[Ambiente.hml]
Url=https://hml.minha-app.test
Permitido=sim
PermiteEscrita=nao

[Seguranca]
HostsBloqueados=minha-app.com.br

[Portao]
MaxDefeitosCriticos=0
MaxDefeitosAltos=0
MaxDefeitosMedios=-1
CoberturaMinima=100
FalhaSemTriagem=barrar
PermitirNaoExecutados=nao
```

Sem `qa.ini`, valem os padrões (zero configuração na CI).

## Painel central (Docker, Next.js)

```bash
echo "EQA_TOKEN=$(openssl rand -hex 32)" > .env
docker compose up -d --build          # API 127.0.0.1:8160 · painel 127.0.0.1:3160
```

Na CI: `EQA_PAINEL=https://… EQA_TOKEN=… eqa enviar`. O servidor **não confia** no pacote recebido: confere
a corrente e o hash de cada evidência, recalcula tudo e recusa (422) o que foi adulterado. O painel mostra os
projetos, o histórico de aprovação e o detalhe de cada rodada, com evidências. O token fica só no servidor
Next.

Não usa Redis nem banco: o registro em disco já é a fonte da verdade. Veja
[`docs/arquitetura.md`](docs/arquitetura.md).

## Fábrica de esteira e BI

Com acesso ao GitHub (login do `gh`, `GITHUB_TOKEN` ou `GH_TOKEN`), o `eqa servir` liga mais duas coisas no
painel:

- **Nova esteira**: você escolhe o repositório numa lista. A fábrica baixa o código, roda o gerador do
  ZEST Pipeline (`zest pipeline`, binário em `--zest` ou `EQA_ZEST`) e completa a esteira com a promoção de
  ambiente (`pe esteira conferir`, do proibido-entrada), o portão de QA (`eqa`, fixado por commit) e o
  agregador `esteira-ok`. O resultado vira um **PR**; nada muda no repositório até o merge. Depois, **Ativar
  proteção** cria `dev`/`hml` se faltarem e aplica as regras: só entra por PR com `esteira-ok` verde.
- **Qualquer stack, Linux e Windows**: a fábrica detecta como cada parte do repositório testa e roda tudo
  numa matriz (Linux, Windows e, se quiser, macOS). O portão junta os resultados dos sistemas: uma falha só no
  Windows também barra o merge.

  | Stack | Ferramenta | Lido como |
  |---|---|---|
  | Go | `go test -json` | gotest |
  | .NET (C#, F#, VB) | `dotnet test` (VSTest ou Microsoft.Testing.Platform) | TRX |
  | Node/TypeScript | vitest, jest (inclui CRA), mocha, `node --test`, playwright; outro runner vira `npm test` | jest, junit, playwright, comando |
  | Python | pytest (pip, poetry, uv) | JUnit |
  | Java/Kotlin | Maven, Gradle (inclui Android) | JUnit |
  | PHP | PHPUnit, Pest (Laravel incluso) | JUnit |
  | Ruby | RSpec; minitest via `rake test` | rspec, comando |
  | Rust | `cargo test` | cargo |
  | Dart/Flutter | `dart test`, `flutter test` | dart |
  | outros | `make test` (Linux) | comando |

  Sem teste nenhum, a esteira sai mesmo assim (build, segurança, promoção, portão) e o portão aprova com aviso
  "sem evidência" até existir teste. Para ver a esteira de uma pasta sem GitHub: `eqa esteira gerar --pasta .`.
- **Corrigir**: escolha o repositório e o painel lê a última execução de cada esteira e os deploys
  (Vercel, Netlify e afins publicam o resultado no GitHub). Cada falha vira uma causa em português e, quando
  dá, um botão que corrige abrindo um PR — que passa pela esteira como qualquer mudança:

  | Problema | Correção |
  |---|---|
  | esteira gerada por versão antiga da fábrica | atualiza o PR da esteira |
  | imagem Docker com vulnerabilidades corrigíveis (alpine, debian, ubuntu) | atualiza os pacotes do sistema na imagem final |
  | dependências npm vulneráveis | `npm audit fix` (sem rodar script do projeto); se não bastar, sobe a versão maior indicada e avisa no PR |
  | deploy bloqueado pela Vercel | diz se é o e-mail do commit ou a conta ligada à Vercel; com `EQA_VERCEL_TOKEN`, publica pela conta dona |
  | portão barrou, outras falhas | mostra o erro e os passos (o portão barrando é ele fazendo o trabalho) |

- **BI**: lê os artefatos `qa-relatorio` (`decisao.json`) e as execuções da CI de cada repositório com
  esteira: aprovação do portão por dia, motivos de bloqueio, testes que mais falham, saúde por repositório.

```bash
EQA_TOKEN=$(openssl rand -hex 32) EQA_ZEST=/caminho/zest eqa servir --endereco 127.0.0.1:8160 --dados ./dados
cd web && EQA_TOKEN=<o mesmo> npm run build && npx next start -p 3160 -H 127.0.0.1
```

As rotas que agem no GitHub exigem o `EQA_TOKEN` mesmo localmente; o token do GitHub fica só no servidor Go.

## Com o Claude Code

- Ganchos: [`exemplos/claude/settings.json`](exemplos/claude/settings.json). `eqa gancho pre` nega editar
  `.qa/` à mão e ler `.env`, chaves e arquivos de sessão, e pede confirmação para `git push --force`.
  `eqa gancho parada` não deixa encerrar a sessão com o registro corrompido.
- Comando: [`exemplos/claude/qa-validar.md`](exemplos/claude/qa-validar.md) (`/qa-validar <história>`).

Os ganchos são uma rede de proteção, não um sandbox: as regras são por padrão de texto.

## Desenvolvimento

```bash
go test -race ./...                    # registro, núcleo, portão, importadores, API, painel, ganchos, CLI ponta a ponta
go build -o bin/eqa ./cmd/eqa
cd web && npm ci && npm run typecheck && npm run build
```

Release: `git tag v0.1.0 && git push origin v0.1.0` gera binários para Linux, Windows e macOS, com `SHA256SUMS`.

## Licença e créditos

[LGPL 2.1 ou posterior](LICENSE), a mesma do `proibido-entrada`. Inspiração conceitual e o que **não** foi
copiado: [CREDITOS.md](CREDITOS.md).
