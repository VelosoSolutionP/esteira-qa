import Link from "next/link";
import { gh, type Diagnostico, type RepoGH } from "@/lib/github";
import { BotaoCorrigir, BotaoCorrigirTodos, ConectarVercel } from "./botao";

export const dynamic = "force-dynamic";

const nome = /^[A-Za-z0-9_.-]{1,100}\/[A-Za-z0-9_.-]{1,100}$/;

export default async function Corrigir({ searchParams }: { searchParams: Promise<{ repo?: string }> }) {
  const { repo } = await searchParams;
  let repos: RepoGH[] = [];
  try {
    repos = await gh.repos();
  } catch {
    return (
      <div className="cartao mx-auto mt-16 max-w-xl p-8">
        <h1 className="text-lg font-semibold">Diagnóstico desligado</h1>
        <p className="mt-2 text-tinta2">O <code>eqa servir</code> precisa de acesso ao GitHub (login do <code>gh</code>).</p>
      </div>
    );
  }
  let diag: Diagnostico | null = null;
  let erro = "";
  if (repo && nome.test(repo)) {
    try {
      diag = await gh.diagnostico(repo);
    } catch (e) {
      erro = (e as Error).message;
    }
  }
  return (
    <div className="space-y-6">
      <header>
        <div className="text-xs text-tinta2">Diagnóstico</div>
        <h1 className="mt-1 text-3xl font-semibold tracking-tight">
          O que está <span className="brilho">quebrado</span>, e o conserto
        </h1>
        <p className="mt-2 max-w-2xl text-tinta2">
          Lê a última execução de cada esteira e os deploys do repositório, diz a causa em português e, quando dá, corrige: abre um PR
          (que passa pela esteira como qualquer mudança) ou faz o commit que falta.
        </p>
      </header>

      <form className="cartao flex flex-wrap items-center gap-3 p-4" action="/corrigir">
        <select name="repo" defaultValue={repo ?? ""} className="min-w-72 rounded-xl border border-linha bg-[#0b0d13] px-3 py-2">
          <option value="" disabled>
            Escolha o repositório
          </option>
          {repos.map((r) => (
            <option key={r.nome} value={r.nome}>
              {r.nome}
              {r.esteira ? " · com esteira" : ""}
            </option>
          ))}
        </select>
        <button className="botao-pri" type="submit">
          Diagnosticar
        </button>
        <BotaoCorrigirTodos
          repo={diag?.repo ?? ""}
          problemas={diag?.problemas.filter((p) => p.auto && p.acao).map(({ id, titulo }) => ({ id, titulo })) ?? []}
        />
        {diag && !diag.problemas.some((p) => p.auto) && diag.problemas.some((p) => p.pedeVercel) && (
          <span className="text-xs text-[#f0b45d]">conecte a Vercel no card abaixo para habilitar</span>
        )}
        {diag && <span className="text-xs text-tinta3">verificado {new Date(diag.verificado).toLocaleTimeString("pt-BR")}</span>}
      </form>

      {erro && <div className="cartao border-[#e76624]/50 p-4 text-[#f08a5d]">✕ {erro}</div>}

      {diag && (
        <>
          <section className="grid gap-4 md:grid-cols-2">
            <div className="cartao p-5">
              <div className="cartao-titulo">Esteiras · última execução</div>
              {diag.execucoes.length === 0 && <p className="mt-3 text-tinta2">Nenhuma execução de workflow neste repositório.</p>}
              <ul className="mt-3 space-y-2">
                {diag.execucoes.map((x) => (
                  <li key={x.id} className="flex items-center justify-between gap-3">
                    <a href={x.html_url} target="_blank" rel="noreferrer" className="truncate hover:underline">
                      {x.name} <span className="text-tinta3">· {x.head_branch}</span>
                    </a>
                    {x.status === "completed" ? (
                      <Estado c={x.conclusion} />
                    ) : (
                      <span className="rounded-full bg-s1/15 px-2 py-0.5 text-xs font-semibold text-s1">◌ rodando</span>
                    )}
                  </li>
                ))}
              </ul>
            </div>
            <div className="cartao p-5">
              <div className="cartao-titulo">Deploys</div>
              {!diag.deploy && <p className="mt-3 text-tinta2">Nenhum deploy publicado no GitHub (Vercel, Netlify…).</p>}
              {diag.deploy && (
                <div className="mt-3 space-y-1">
                  <div className="flex items-center justify-between">
                    <span>
                      último em <b>{diag.deploy.ambiente}</b>
                    </span>
                    <Estado c={diag.deploy.estado} />
                  </div>
                  <p className="text-tinta2">{diag.deploy.descricao}</p>
                  <p className="text-xs text-tinta3">
                    {diag.deploy.falhos} de {diag.deploy.vistos} recentes falharam
                  </p>
                </div>
              )}
            </div>
          </section>

          {diag.rodando > 0 && (
            <div className="cartao border-l-4 border-l-s1 p-5">
              <p className="font-semibold">◌ A esteira está rodando com as últimas mudanças</p>
              <p className="mt-1 text-tinta2">
                O resultado anterior não vale mais. Em alguns minutos clique em <b>Diagnosticar</b> de novo para ver o resultado novo.
              </p>
            </div>
          )}

          {diag.problemas.length === 0 && diag.rodando > 0 ? null : diag.problemas.length === 0 ? (
            <div className="cartao p-8 text-center">
              <div className="text-2xl">✓</div>
              <p className="mt-2 font-semibold">Nada quebrado</p>
              <p className="text-tinta2">A última execução de cada esteira e o último deploy estão bem.</p>
            </div>
          ) : (
            <section className="space-y-4">
              <h2 className="cartao-titulo">
                {diag.problemas.length} problema(s) · {diag.problemas.filter((p) => p.auto).length} com correção automática
              </h2>
              {diag.problemas.map((p) => (
                <article key={p.id} className={`cartao border-l-4 p-5 ${p.auto ? "border-l-s1" : "border-l-[#e76624]"}`}>
                  <div className="flex flex-wrap items-start justify-between gap-2">
                    <h3 className="text-base font-semibold">{p.titulo}</h3>
                    <span className="rounded-full border border-linha px-2 py-0.5 text-[11px] text-tinta2">
                      {p.auto ? "corrige sozinho" : p.pedeVercel ? "corrige ao conectar a Vercel" : "precisa de você"}
                    </span>
                  </div>
                  <p className="mt-1 text-xs text-tinta3">
                    em {p.onde}
                    {p.link && (
                      <>
                        {" · "}
                        <a href={p.link} target="_blank" rel="noreferrer" className="underline">
                          abrir ↗
                        </a>
                      </>
                    )}
                  </p>
                  <p className="mt-3 text-tinta2">{p.causa}</p>
                  {p.trecho && p.trecho.length > 0 && (
                    <pre className="mt-3 overflow-x-auto rounded-xl bg-[#080a0f] p-3 font-mono text-[12px] leading-relaxed text-tinta2">{p.trecho.join("\n")}</pre>
                  )}
                  {p.auto && p.acao && (
                    <div className="mt-4">
                      <BotaoCorrigir repo={diag!.repo} id={p.id} rotulo={p.acao} />
                    </div>
                  )}
                  {p.pedeVercel && (
                    <div className="mt-4">
                      <ConectarVercel />
                    </div>
                  )}
                  {p.passos && p.passos.length > 0 && (
                    <ol className="mt-4 list-decimal space-y-1 pl-5 text-tinta2">
                      {p.passos.map((x) => (
                        <li key={x}>{x}</li>
                      ))}
                    </ol>
                  )}
                </article>
              ))}
            </section>
          )}
          <p className="text-xs text-tinta3">
            Depois de corrigir, a esteira roda de novo no PR. <Link href={`/corrigir?repo=${encodeURIComponent(diag.repo)}`} className="underline">Diagnosticar de novo</Link>
          </p>
        </>
      )}
    </div>
  );
}

function Estado({ c }: { c: string }) {
  const ok = c === "success";
  const ruim = c === "failure" || c === "error";
  return (
    <span className={`shrink-0 rounded-full px-2 py-0.5 text-[11px] font-semibold ${ok ? "bg-[#00a888]/15 text-[#3fcf8e]" : ruim ? "bg-[#e76624]/15 text-[#f08a5d]" : "bg-placa2 text-tinta2"}`}>
      {ok ? "✓ ok" : ruim ? "✕ falhou" : c || "—"}
    </span>
  );
}
