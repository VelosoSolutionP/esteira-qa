import Link from "next/link";
import { api, nomeVeredito, pct, type Execucao } from "@/lib/api";
import { BarraStatus, Etiqueta, Kpi, Portao, quando } from "@/components/ui";

export const dynamic = "force-dynamic";

export default async function Rodada({ params }: { params: Promise<{ projeto: string; id: string }> }) {
  const { projeto, id } = await params;
  const d = await api.rodada(decodeURIComponent(projeto), id);
  const m = d.decisao.metricas;
  const r = d.estado.rodada;
  const execs = new Map<string, Execucao[]>();
  for (const x of d.estado.execucoes ?? []) execs.set(x.cenarioId, [...(execs.get(x.cenarioId) ?? []), x]);
  const evid = (caminho: string) => `/evidencia/${projeto}/${caminho.replace(/^evidencias\//, "")}`;

  return (
    <>
      <div className="mb-1 text-xs text-zinc-500">
        <Link href="/rodadas">Rodadas enviadas</Link> / <Link href={`/p/${projeto}`}>{decodeURIComponent(projeto)}</Link> /
      </div>
      <div className="flex flex-wrap items-start justify-between gap-4">
        <div>
          <h1 className="text-xl font-semibold">{r.titulo}</h1>
          <div className="text-xs text-zinc-500">
            {quando(r.criadaEm)}
            {r.branch && ` · ${r.branch}`}
            {r.commit && ` · ${r.commit.slice(0, 7)}`} · {nomeVeredito[m.veredito]}
          </div>
        </div>
        <Portao aprovado={d.decisao.aprovado} integra={d.auditoria.length === 0} />
      </div>

      {d.auditoria.length > 0 && (
        <div className="mt-4 rounded-lg border border-ko p-4 text-ko">
          <b>Auditoria falhou: não confie nos números abaixo.</b>
          <ul className="mt-1 list-disc pl-5">{d.auditoria.map((a, i) => <li key={i}>{a.mensagem}</li>)}</ul>
        </div>
      )}

      <div className="mt-6 grid grid-cols-2 gap-3 md:grid-cols-5">
        <Kpi valor={m.totais.cenarios} rotulo="cenários" />
        <Kpi valor={pct(m.taxaAprovacao)} rotulo="aprovação" />
        <Kpi valor={pct(m.cobertura)} rotulo="requisitos exercitados" />
        <Kpi valor={`${m.defeitosAbertos.critica ?? 0} · ${m.defeitosAbertos.alta ?? 0}`} rotulo="defeitos crítica · alta" />
        <Kpi valor={m.totais.evidencias} rotulo="evidências (SHA-256)" />
      </div>
      <div className="mt-3"><BarraStatus porStatus={m.porStatus} /></div>

      {(d.decisao.barreiras.length > 0 || d.decisao.avisos.length > 0) && (
        <section className="mt-8">
          <h2 className="mb-2 font-semibold">Por que o portão decidiu assim</h2>
          <ul className="space-y-2">
            {d.decisao.barreiras.map((b) => (
              <li key={b.codigo} className="text-ko">
                <b>✘ {b.mensagem}</b>
                {b.itens && <ul className="ml-5 list-disc font-mono text-xs">{b.itens.map((i) => <li key={i}>{i}</li>)}</ul>}
              </li>
            ))}
            {d.decisao.avisos.map((b) => (
              <li key={b.codigo} className="text-bl">
                ! {b.mensagem}
                {b.itens && <ul className="ml-5 list-disc font-mono text-xs">{b.itens.map((i) => <li key={i}>{i}</li>)}</ul>}
              </li>
            ))}
          </ul>
        </section>
      )}

      {m.requisitos && m.requisitos.length > 0 && (
        <section className="mt-8">
          <h2 className="mb-2 font-semibold">Rastreabilidade</h2>
          <div className="cartao overflow-hidden">
            <table className="w-full">
              <tbody>
                {m.requisitos.map((q) => (
                  <tr key={q.id} className="border-b border-zinc-100 last:border-0 dark:border-zinc-800">
                    <td className="p-3 font-mono text-xs">{q.id}</td>
                    <td className="p-3">{q.texto}</td>
                    <td className="p-3 font-mono text-xs">{q.cenarios.join(", ") || "—"}</td>
                    <td className="p-3"><Etiqueta valor={q.situacao} /></td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        </section>
      )}

      {d.estado.achados && d.estado.achados.length > 0 && (
        <section className="mt-8">
          <h2 className="mb-2 font-semibold">Achados</h2>
          <div className="grid gap-3 md:grid-cols-2">
            {d.estado.achados.map((a) => (
              <div key={a.id} className={`cartao p-4 ${a.aberto ? "" : "opacity-60"}`}>
                <div className="flex items-center gap-2 text-xs text-zinc-500">
                  <span className="font-mono">{a.id}</span> {a.tipo}
                  {a.seguranca && <span className="text-ko">segurança</span>}
                  {!a.aberto && <span>fechado: {a.motivoFechamento}</span>}
                </div>
                <div className="mt-1 font-medium">{a.titulo}</div>
                {a.severidade && (
                  <div className="mt-2 text-xs">
                    <b>{a.severidade}</b> · <b>{a.prioridade}</b>
                    <div className="text-zinc-500">severidade: {a.justSeveridade}</div>
                    <div className="text-zinc-500">prioridade: {a.justPrioridade}</div>
                  </div>
                )}
                {a.esperado && (
                  <div className="mt-2 text-xs">
                    <div>esperado: {a.esperado}</div>
                    <div>obtido: {a.obtido}</div>
                  </div>
                )}
              </div>
            ))}
          </div>
        </section>
      )}

      <section className="mt-8">
        <h2 className="mb-2 font-semibold">Cenários e evidências</h2>
        {(m.cenarios ?? []).map((c) => (
          <details key={c.id} className="cartao mb-2">
            <summary className="flex cursor-pointer items-center gap-2 p-3">
              <Etiqueta valor={c.status} />
              <span className="font-mono text-xs">{c.id}</span> {c.titulo}
              <span className="text-xs text-zinc-500">
                {c.camada}
                {Object.entries(c.porConfig ?? {}).map(([k, v]) => ` · ${k}: ${v}`)}
              </span>
            </summary>
            <div className="space-y-3 px-4 pb-4">
              {(execs.get(c.id) ?? []).map((x) => (
                <div key={x.id} className="border-t border-zinc-100 pt-3 dark:border-zinc-800">
                  <div className="text-xs">
                    <span className="font-mono">{x.id}</span> <Etiqueta valor={x.status} />{" "}
                    <span className="text-zinc-500">
                      {x.executor}
                      {x.config && ` · ${x.config}`} · {quando(x.em)}
                      {x.duracaoMs ? ` · ${x.duracaoMs} ms` : ""}
                      {x.instavel && " · instável"}
                    </span>
                  </div>
                  {x.notas && <div className="mt-1 text-xs">{x.notas}</div>}
                  <div className="mt-2 flex flex-wrap gap-3">
                    {(x.evidencias ?? []).map((e) => (
                      <a key={e.sha256} href={evid(e.caminho)} target="_blank" rel="noreferrer" className="text-xs hover:underline">
                        {e.tipo?.startsWith("image/") && (
                          // eslint-disable-next-line @next/next/no-img-element
                          <img src={evid(e.caminho)} alt={e.nome} loading="lazy" className="mb-1 max-h-40 rounded border border-zinc-200 dark:border-zinc-800" />
                        )}
                        {e.nome} <span className="font-mono text-zinc-500">{e.sha256.slice(0, 10)}…</span>
                      </a>
                    ))}
                  </div>
                </div>
              ))}
            </div>
          </details>
        ))}
      </section>

      <footer className="mt-10 font-mono text-xs text-zinc-500">cabeça do registro {m.cabeca}</footer>
    </>
  );
}
