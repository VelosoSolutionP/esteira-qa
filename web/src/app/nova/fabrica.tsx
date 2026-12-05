"use client";

import { useEffect, useMemo, useState, useTransition } from "react";
import type { Check, Esteira, PR, RepoGH } from "@/lib/github";
import { criar, previa, proteger, situacaoPR } from "./acoes";

const descJob: Record<string, string> = {
  go: "gofmt, vet, testes com -race, govulncheck, gosec",
  "node-web": "typecheck, build, npm audit",
  dotnet: "build, testes, pacotes vulneráveis",
  security: "Trivy: segredos, configuração, dependências",
  image: "imagem Docker + Trivy",
  "image-web": "imagem Docker do front + Trivy",
  promocao: "pe esteira conferir: nada pula dev → hml → main",
  "portao-qa": "eqa: testes viram evidência; política do qa.ini",
  "esteira-ok": "único check exigido para o merge",
};

export function Fabrica({ repos, inicial }: { repos: RepoGH[]; inicial?: string }) {
  const [busca, setBusca] = useState("");
  const [sel, setSel] = useState<string | null>(inicial ?? null);
  const [est, setEst] = useState<Esteira | null>(null);
  const [erro, setErro] = useState<string | null>(null);
  const [pr, setPr] = useState<PR | null>(null);
  const [checks, setChecks] = useState<Check[]>([]);
  const [passos, setPassos] = useState<{ acao: string; alvo: string }[] | null>(null);
  const [verYml, setVerYml] = useState(false);
  const [pend, iniciar] = useTransition();
  const [acao, setAcao] = useState<string>("");

  const lista = useMemo(() => {
    const q = busca.trim().toLowerCase();
    return repos.filter((r) => !q || r.nome.toLowerCase().includes(q) || (r.descricao ?? "").toLowerCase().includes(q));
  }, [busca, repos]);
  const repo = repos.find((r) => r.nome === sel);

  const escolher = (nome: string) => {
    setSel(nome);
    setEst(null);
    setErro(null);
    setPr(null);
    setChecks([]);
    setPassos(null);
    setVerYml(false);
    setAcao("previa");
    iniciar(async () => {
      const [p, s] = await Promise.all([previa(nome), situacaoPR(nome)]);
      if (p.ok) setEst({ ...p.dados, pilhas: p.dados.pilhas ?? [], jobsZest: p.dados.jobsZest ?? [], jobs: p.dados.jobs ?? [], avisos: p.dados.avisos ?? [] });
      else setErro(p.erro);
      if (s.ok && s.dados.pr) {
        setPr(s.dados.pr);
        setChecks(s.dados.checks ?? []);
      }
    });
  };

  useEffect(() => {
    if (inicial) escolher(inicial);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  // acompanha os checks do PR enquanto houver algum rodando
  useEffect(() => {
    if (!sel || !pr || pr.merged || pr.state !== "open") return;
    const rodando = checks.length === 0 || checks.some((c) => c.status !== "completed");
    if (!rodando) return;
    const t = setTimeout(async () => {
      const s = await situacaoPR(sel);
      if (s.ok && s.dados.pr) {
        setPr(s.dados.pr);
        setChecks(s.dados.checks ?? []);
      }
    }, 8000);
    return () => clearTimeout(t);
  }, [sel, pr, checks]);

  const onCriar = () => {
    if (!sel) return;
    setAcao("criar");
    setErro(null);
    iniciar(async () => {
      const r = await criar(sel);
      if (!r.ok) return setErro(r.erro);
      setPr(r.dados.pr);
      setChecks([]);
      setPassos(null);
    });
  };
  const onProteger = () => {
    if (!sel) return;
    setAcao("proteger");
    setErro(null);
    iniciar(async () => {
      const r = await proteger(sel);
      if (!r.ok) return setErro(r.erro);
      setPassos(r.dados.passos ?? []);
    });
  };

  const ok = checks.find((c) => c.name === "esteira-ok");

  return (
    <div className="grid gap-6 lg:grid-cols-[360px_1fr]">
      <section className="cartao flex max-h-[78vh] flex-col p-3">
        <div className="relative p-1">
          <input value={busca} onChange={(e) => setBusca(e.target.value)} placeholder={`Buscar entre ${repos.length} repositórios…`}
            className="w-full rounded-xl border border-linha bg-placa2 px-3 py-2.5 text-sm outline-none placeholder:text-tinta3 focus:border-s1" />
        </div>
        <ul className="mt-2 flex-1 space-y-1 overflow-y-auto pr-1">
          {lista.map((r) => (
            <li key={r.nome}>
              <button onClick={() => escolher(r.nome)}
                className={`w-full rounded-xl px-3 py-2.5 text-left transition ${sel === r.nome ? "bg-s1/15 ring-1 ring-s1/50" : "hover:bg-placa2"}`}>
                <div className="flex items-center justify-between gap-2">
                  <span className="truncate font-semibold">{r.nome.split("/")[1]}</span>
                  <span className="flex shrink-0 items-center gap-1.5">
                    {r.esteira && <span className="rounded-md bg-s3/15 px-1.5 py-0.5 text-[10px] font-semibold text-s3">esteira</span>}
                    {r.privado && <span className="rounded-md bg-placa2 px-1.5 py-0.5 text-[10px] text-tinta3">privado</span>}
                  </span>
                </div>
                <div className="mt-0.5 flex gap-2 text-[11px] text-tinta3">
                  <span>{r.linguagem || "—"}</span>
                  <span>·</span>
                  <span className="truncate">{r.descricao || r.nome.split("/")[0]}</span>
                </div>
              </button>
            </li>
          ))}
          {lista.length === 0 && <li className="p-4 text-center text-tinta3">Nada encontrado.</li>}
        </ul>
      </section>

      <section className="space-y-6">
        {!sel && (
          <div className="cartao grid h-full min-h-80 place-items-center p-10 text-center">
            <div>
              <div className="text-4xl">⟵</div>
              <div className="mt-3 text-lg font-semibold">Escolha um repositório</div>
              <p className="mt-1 text-tinta2">A prévia mostra os jobs e o arquivo antes de qualquer mudança.</p>
            </div>
          </div>
        )}

        {sel && (
          <div className="cartao p-6">
            <div className="flex flex-wrap items-start justify-between gap-4">
              <div>
                <div className="text-xs text-tinta3">{sel.split("/")[0]}</div>
                <h2 className="text-2xl font-semibold">{sel.split("/")[1]}</h2>
                {repo && (
                  <div className="mt-1 text-xs text-tinta2">
                    branch padrão <span className="font-mono">{repo.padrao}</span> · {repo.linguagem || "—"}
                    {est && <> · stack detectada: <b className="text-tinta">{est.pilhas.length ? est.pilhas.join(", ") : "nenhuma suportada"}</b></>}
                  </div>
                )}
              </div>
              <div className="flex gap-2">
                <button className="botao-pri" disabled={!est || !est.suportado || pend} onClick={onCriar}>
                  {pend && acao === "criar" ? "Abrindo PR…" : pr ? "Atualizar PR da esteira" : "Criar esteira (abrir PR)"}
                </button>
              </div>
            </div>

            {pend && acao === "previa" && <Carregando texto="Baixando o código e rodando o gerador do ZEST…" />}
            {erro && <div className="mt-5 rounded-xl border border-ko/40 bg-ko/10 p-3 text-sm text-[#f07a7a]">✕ {erro}</div>}

            {est && (
              <>
                {est.avisos?.map((a) => (
                  <div key={a} className="mt-4 rounded-xl border border-s4/40 bg-s4/10 p-3 text-xs text-[#e8b04a]">! {a}</div>
                ))}
                <Fluxo est={est} checks={checks} />
                <div className="mt-5 flex flex-wrap items-center gap-3 text-[11px] text-tinta3">
                  <span>eqa <span className="font-mono">{est.eqaCommit.slice(0, 7)}</span></span>
                  <span>pe <span className="font-mono">{est.peCommit.slice(0, 7)}</span></span>
                  <span>{est.temQaIni ? "qa.ini do repositório" : "qa.ini padrão incluído no PR"}</span>
                  <button className="text-s1 hover:underline" onClick={() => setVerYml((v) => !v)}>
                    {verYml ? "esconder" : "ver"} .github/workflows/ci.yml
                  </button>
                </div>
                {verYml && (
                  <pre className="mt-3 max-h-[480px] overflow-auto rounded-xl border border-linha bg-[#0b0d13] p-4 font-mono text-[11.5px] leading-relaxed text-tinta2">
                    {est.ci}
                  </pre>
                )}
              </>
            )}
          </div>
        )}

        {sel && pr && (
          <div className="cartao p-6">
            <div className="flex flex-wrap items-center justify-between gap-3">
              <div>
                <div className="cartao-titulo">Passo 2 · PR da esteira</div>
                <a href={pr.html_url} target="_blank" rel="noreferrer" className="mt-1 block text-lg font-semibold hover:text-s1">
                  #{pr.number} Esteira com portão de QA ↗
                </a>
                <div className="text-xs text-tinta2">
                  {pr.merged ? "merge feito" : pr.state === "open" ? "aberto: a esteira roda no próprio PR" : pr.state}
                </div>
              </div>
              {ok?.status === "completed" ? (
                ok.conclusion === "success" ? (
                  <span className="rounded-full bg-ok/15 px-3 py-1.5 text-sm font-semibold text-[#53c556] ring-1 ring-ok/30">✓ esteira-ok verde</span>
                ) : (
                  <span className="rounded-full bg-ko/15 px-3 py-1.5 text-sm font-semibold text-[#f07a7a] ring-1 ring-ko/30">✕ esteira-ok vermelho</span>
                )
              ) : (
                <span className="rounded-full bg-s4/15 px-3 py-1.5 text-sm font-semibold text-[#e8b04a]">◌ esteira rodando</span>
              )}
            </div>
            {checks.length > 0 && (
              <ul className="mt-4 grid gap-2 sm:grid-cols-2">
                {checks.map((c) => (
                  <li key={c.name}>
                    <a href={c.html_url} target="_blank" rel="noreferrer"
                      className="flex items-center justify-between gap-2 rounded-xl border border-linha bg-placa2 px-3 py-2 text-xs hover:border-tinta3">
                      <span className="truncate">{c.name}</span>
                      <EstadoCheck c={c} />
                    </a>
                  </li>
                ))}
              </ul>
            )}
          </div>
        )}

        {sel && (pr || est) && (
          <div className="cartao p-6">
            <div className="flex flex-wrap items-center justify-between gap-4">
              <div className="max-w-xl">
                <div className="cartao-titulo">Passo 3 · Travar o merge</div>
                <p className="mt-2 text-tinta2">
                  Cria as branches <span className="font-mono">dev</span> e <span className="font-mono">hml</span> se faltarem e ativa as regras:
                  dev, hml e main só recebem por PR com <span className="font-mono">esteira-ok</span> verde, sem force push e sem apagar branch.
                  Faça depois do merge do PR da esteira.
                </p>
                {repo && !repo.admin && <p className="mt-2 text-xs text-[#e8b04a]">Sua conta não é admin deste repositório.</p>}
              </div>
              <button className="botao-sec" disabled={pend || (repo && !repo.admin)} onClick={onProteger}>
                {pend && acao === "proteger" ? "Aplicando…" : "Ativar proteção"}
              </button>
            </div>
            {passos && (
              <ul className="mt-4 space-y-1 text-xs">
                {passos.map((p) => (
                  <li key={p.acao + p.alvo} className="text-[#53c556]">✓ {p.acao}: <span className="font-mono">{p.alvo}</span></li>
                ))}
              </ul>
            )}
          </div>
        )}
      </section>
    </div>
  );
}

function EstadoCheck({ c }: { c: Check }) {
  if (c.status !== "completed") return <span className="font-semibold text-[#e8b04a]">◌</span>;
  if (c.conclusion === "success") return <span className="font-semibold text-[#53c556]">✓</span>;
  if (c.conclusion === "skipped") return <span className="text-tinta3">–</span>;
  return <span className="font-semibold text-[#f07a7a]">✕</span>;
}

function Carregando({ texto }: { texto: string }) {
  return (
    <div className="mt-6 flex items-center gap-3 text-tinta2">
      <span className="h-4 w-4 animate-spin rounded-full border-2 border-s1 border-t-transparent" />
      {texto}
    </div>
  );
}

/** Desenho da esteira: base do ZEST + jobs da VelosoSolution, todos convergindo no esteira-ok. */
function Fluxo({ est, checks }: { est: Esteira; checks: Check[] }) {
  const nossos = ["promocao", "portao-qa"];
  const estado = (job: string) => checks.find((c) => c.name.toLowerCase() === job || c.name.toLowerCase().startsWith(job))?.conclusion;
  const Job = ({ nome, cor }: { nome: string; cor: string }) => {
    const e = estado(nome);
    return (
      <div className="rounded-xl border border-linha bg-placa2 px-3 py-2.5" style={{ boxShadow: `inset 3px 0 0 ${cor}` }}>
        <div className="flex items-center justify-between gap-2">
          <span className="font-mono text-xs font-semibold text-tinta">{nome}</span>
          {e === "success" && <span className="text-xs text-[#53c556]">✓</span>}
          {e === "failure" && <span className="text-xs text-[#f07a7a]">✕</span>}
        </div>
        <div className="mt-0.5 text-[11px] leading-snug text-tinta3">{descJob[nome] ?? "job do ZEST Pipeline"}</div>
      </div>
    );
  };
  return (
    <div className="mt-6 grid items-center gap-4 md:grid-cols-[1fr_1fr_auto_200px]">
      <div className="space-y-2">
        <div className="text-[11px] font-semibold uppercase tracking-wider text-tinta3">Base · ZEST Pipeline</div>
        {est.jobsZest.map((j) => <Job key={j} nome={j} cor="#338ced" />)}
      </div>
      <div className="space-y-2">
        <div className="text-[11px] font-semibold uppercase tracking-wider text-tinta3">Esteira · VelosoSolution</div>
        {nossos.map((j) => <Job key={j} nome={j} cor="#00a888" />)}
      </div>
      <div className="hidden text-2xl text-tinta3 md:block">→</div>
      <div className="rounded-2xl border border-s1/50 bg-gradient-to-br from-s1/20 to-s3/10 p-4 text-center shadow-[0_0_40px_-12px_rgb(51_140_237/0.7)]">
        <div className="font-mono text-sm font-bold">esteira-ok</div>
        <div className="mt-1 text-[11px] text-tinta2">único check exigido · verde = merge liberado</div>
      </div>
    </div>
  );
}
