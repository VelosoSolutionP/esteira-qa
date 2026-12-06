package diagnostico

import (
	"strings"
	"testing"
)

const logImagem = "2026-12-05T10:00:00.1Z #24 DONE 1.1s\n" +
	"2026-12-05T10:00:01.1Z │ zest-ci/img-back:0ca2 (alpine 3.24.4) │     alpine      │       10        │    -    │\n" +
	"2026-12-05T10:00:01.2Z Total: 10 (HIGH: 10, CRITICAL: 0)\n" +
	"2026-12-05T10:00:01.3Z │ busybox       │ CVE-2026-140044 │ HIGH     │ fixed  │ 1.37.0-r31 │ 1.37.0-r32 │\n"

const logFS = "│ video/package-lock.json          │    npm     │        3        │    -    │         -         │\n" +
	"│ web/package-lock.json          │    npm     │        0        │    -    │         -         │\nTotal: 3 (HIGH: 3, CRITICAL: 0)\n"

func TestRegras(t *testing.T) {
	casos := []struct {
		job, log, id string
		auto         bool
	}{
		{".NET", "MSBUILD : error MSB1003: Specify a project or solution file. The current", EsteiraVelha, true},
		{"Promoção de ambiente (pe)", "fatal: could not read Username for 'https://github.com': No such device", EsteiraVelha, true},
		{".NET", "Solution folder 'backend' already contains a project with the filename 'A.csproj'.", EsteiraVelha, true},
		{"Imagem infrastructure/docker/api.Dockerfile", `#10 ERROR: failed to calculate checksum of ref x::y: "/backend/src": not found`, EsteiraVelha, true},
		{"Testes (windows)", "Docker.DotNet.DockerImageNotFoundException : No such image: redis:7-alpine", EsteiraVelha, true},
		{"Node ia", "##[error]Some specified paths were not resolved, unable to cache dependencies.", EsteiraVelha, true},
		{"Imagem back/Dockerfile", logImagem, "imagem:back/Dockerfile", true},
		{"Segurança do repositório", logFS, "npm:video/package-lock.json", true},
		{"Node video", "found 4 vulnerabilities (1 moderate, 3 high)", "npm:video/package-lock.json", true},
		{"Portão de QA (eqa)", "if x; then echo \"::error::os testes não rodaram\"; fi\n##[error]cenário(s) falharam sem achado classificado: CEN-003\n  cenários  70 | passou 64, falhou 6", "portao:Portão de QA (eqa)", false},
		{"Go .", "--- FAIL: TestX\n##[error]Process completed with exit code 1.\nerror: algo", "falha:Go .", false},
	}
	for _, c := range casos {
		ps := AnalisarJob(c.job, "", c.log)
		if len(ps) != 1 || ps[0].ID != c.id || ps[0].Auto != c.auto {
			t.Errorf("%s: %+v", c.job, ps)
		}
	}
}

func TestJuntarUneJobs(t *testing.T) {
	ps := Juntar(append(AnalisarJob(".NET", "", "Specify a project or solution file"), AnalisarJob("Node ia", "", "Some specified paths were not resolved, unable to cache")...))
	if len(ps) != 1 || ps[0].Onde != ".NET, Node ia" {
		t.Fatalf("%+v", ps)
	}
}

func TestCorrigirDockerfile(t *testing.T) {
	df := "FROM node:22 AS build\nRUN npm ci\nFROM nginx:1.29-alpine\nCOPY --from=build /app/dist /usr/share/nginx/html\nUSER nginx\n"
	got, ok := CorrigirDockerfile(df, SistemaDaImagem(logImagem))
	if !ok || !strings.Contains(got, "FROM nginx:1.29-alpine\n# pacotes") || !strings.Contains(got, "RUN apk upgrade --no-cache\nCOPY") {
		t.Fatalf("%v\n%s", ok, got)
	}
	if _, ok := CorrigirDockerfile(got, "alpine"); ok {
		t.Fatal("não deveria corrigir duas vezes")
	}
	if _, ok := CorrigirDockerfile(df, ""); ok {
		t.Fatal("sem sistema conhecido não corrige")
	}
}

func TestPortaoMostraOVeredito(t *testing.T) {
	ps := AnalisarJob("Portão de QA (eqa)", "", "if x; then echo \"::error::não rodaram\"; fi\n##[error]cenário(s) falharam: CEN-003\n  cenários  70 | passou 64, falhou 6")
	if len(ps[0].Trecho) != 2 || strings.Contains(strings.Join(ps[0].Trecho, ""), "echo") {
		t.Fatalf("%q", ps[0].Trecho)
	}
}

const logTrivyNode = `2026-12-06T04:35:00Z ┌──────────────────────────────────────────────┬──────────┬─────────────────┬─────────┐
2026-12-06T04:35:00Z │                    Target                    │   Type   │ Vulnerabilities │ Secrets │
2026-12-06T04:35:00Z │ zest-ci/img-backend:abc (alpine 3.24.4)      │  alpine  │        7        │    -    │
2026-12-06T04:35:00Z │ opt/yarn-v1.22.22/package.json               │ node-pkg │        0        │    -    │
2026-12-06T04:35:00Z │ usr/local/lib/node_modules/npm/node_modules/tar/package.json │ node-pkg │ 3 │ - │
2026-12-06T04:35:00Z │ usr/local/lib/node_modules/npm/node_modules/cross-spawn/packa- │ node-pkg │ 1 │ - │
2026-12-06T04:35:00Z │ ge.json                                      │          │                 │         │
2026-12-06T04:35:00Z │ app/node_modules/ws/package.json             │ node-pkg │        1        │    -    │
2026-12-06T04:35:00Z │ app/node_modules/@typescript/x/lib/tsc       │ gobinary │        2        │    -    │
2026-12-06T04:35:00Z Total: 7 (HIGH: 7, CRITICAL: 0)`

func TestAnalisarImagemPorOrigem(t *testing.T) {
	a := AnalisarImagem(logTrivyNode)
	if a.Sistema != "alpine" || a.OS != 7 || a.Base != 4 || a.App != 3 || len(a.AppItens) != 2 {
		t.Fatalf("análise: %+v", a)
	}
}

func TestCorrigirImagemNode(t *testing.T) {
	df := "FROM node:22-alpine AS build\nRUN npm ci\nFROM node:22-alpine\nWORKDIR /app\nCOPY --from=build /app/node_modules ./node_modules\nUSER node\nCMD [\"sh\", \"-c\", \"npx prisma migrate deploy && node dist/server.js\"]"
	got, feito, ok := CorrigirImagem(df, AnaliseImagem{Sistema: "alpine", OS: 1, Base: 2})
	if !ok || len(feito) != 2 {
		t.Fatalf("deveria corrigir: %v %v\n%s", ok, feito, got)
	}
	for _, w := range []string{"apk upgrade --no-cache", "rm -rf /usr/local/lib/node_modules/npm", "./node_modules/.bin/prisma migrate deploy", "RUN npm ci"} {
		if !strings.Contains(got, w) {
			t.Fatalf("faltou %q:\n%s", w, got)
		}
	}
	if strings.Contains(got, "npx prisma") {
		t.Fatalf("npx ficou:\n%s", got)
	}
	// a imagem final que roda npm em produção mantém o npm (só atualiza o sistema)
	df2 := "FROM node:22-alpine\nCOPY . .\nCMD [\"npm\", \"start\"]"
	got2, feito2, ok2 := CorrigirImagem(df2, AnaliseImagem{Sistema: "alpine", Base: 2})
	if ok2 || len(feito2) != 0 || got2 != df2 {
		t.Fatalf("não deveria mexer: %v %v\n%s", ok2, feito2, got2)
	}
}

func TestCorrigirImagemEstagioUnico(t *testing.T) {
	df := "FROM node:22-bookworm-slim\nRUN apt-get update \\\n    && apt-get install -y openssl\nWORKDIR /app\nCOPY api/package*.json ./api/\nRUN cd api && npm ci\nCOPY . .\nRUN cd api && DATABASE_URL=x npx prisma generate \\\n    && echo ok\nENV NODE_ENV=production\nCMD [\"node\", \"api/server.mjs\"]"
	got, feito, ok := CorrigirImagem(df, AnaliseImagem{Sistema: "debian", OS: 1, Base: 2})
	if !ok || len(feito) != 2 {
		t.Fatalf("deveria corrigir: %v %v\n%s", ok, feito, got)
	}
	iGen, iRm, iEcho := strings.Index(got, "npx prisma generate"), strings.Index(got, "rm -rf /usr/local/lib/node_modules/npm"), strings.Index(got, "&& echo ok")
	if !(iGen < iEcho && iEcho < iRm) || !strings.Contains(got, "apt-get upgrade") {
		t.Fatalf("ordem errada:\n%s", got)
	}
}
