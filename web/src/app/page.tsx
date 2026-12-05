import Link from "next/link";
import { gh, type PainelBI } from "@/lib/github";
import { PERIODOS, curto, defeitos, duracaoMedia, haQuanto, maisFalham, minutos, motivos, noPeriodo, porDia, taxa, type Periodo } from "@/lib/agregar";
import { Cartao, Chips, Selo, SeloCI, Tile, Trilha } from "@/components/bi";
import { Legenda, LinhasPct, RodadasPorDia, Vazio } from "@/components/graficos";
import { corSerie } from "@/lib/cores";

export const dynamic = "force-dynamic";

export default async function VisaoGeral({ searchParams }: { searchParams: Promise<{ p?: string; forcar?: string }> }) {
  const sp = await searchParams;
  const per: Periodo = sp.p && sp.p in PERIODOS ? (sp.p as Periodo) : "30d";
  const dias = PERIODOS[per];
  let bi: PainelBI;
  try {
    bi = await gh.bi(sp.forcar === "1");
  } catch (e) {
    return <SemFabrica erro={(e as Error).message} />;
  }

  const rods = noPeriodo(bi.rodadas, dias);
  const antes = noPeriodo(bi.rodadas, dias, 1);
  const exs = noPeriodo(bi.execucoes, dias);
  const t = taxa(rods);
  const tAntes = taxa(antes);
  const barradas = rods.filter((r) => !r.aprovado).length;
  const ultimas = bi.repos.map((r) => r.ultima).filter((u) => u != null);
  const defAbertos = ultimas.reduce((s, u) => s + defeitos(u.defeitosAbertos), 0);
  const instaveis = ultimas.reduce((s, u) => s + (u.instaveis?.length ?? 0), 0);
  const aprovCen = ultimas.filter((u) => u.taxaAprovacao != null);
  const mediaCen = aprovCen.length ? aprovCen.reduce((s, u) => s + (u.taxaAprovacao ?? 0), 0) / aprovCen.length : null;
  const verdes = exs.filter((e) => e.status === "completed" && e.conclusao === "success").length;
  const concluidas = exs.filter((e) => e.status === "completed").length;

  // linhas: até 4 repositórios (os com mais rodadas no período), cor fixa por repositório
  const ordemRepos = [...new Set(bi.repos.map((r) => r.nome))].sort();
  const cor = (repo: string) => corSerie(ordemRepos.indexOf(repo));
  const topo = [...new Set(rods.map((r) => r.repo))]
    .map((repo) => ({ repo, n: rods.filter((r) => r.repo === repo).length }))
    .sort((a, b) => b.n - a.n)
    .slice(0, 4)
    .map((x) => x.repo);
  const series = topo.map((repo) => ({
    nome: curto(repo),
    cor: ordemRepos.length <= 4 ? cor(repo) : corSerie(topo.indexOf(repo)),
    pontos: rods.filter((r) => r.repo === repo && r.taxaAprovacao != null)
      .map((r) => ({ t: Date.parse(r.em), v: r.taxaAprovacao as number, rotulo: r.branch })),
  }));
  const mot = motivos(rods);
  const maxMot = Math.max(1, ...mot.map((m) => m.n));
  const falham = maisFalham(rods).slice(0, 6);

  const delta =
    t != null && tAntes != null
      ? { texto: `${t - tAntes >= 0 ? "▲" : "▼"} ${Math.abs(t - tAntes).toFixed(0)} p.p.`, bom: t - tAntes === 0 ? null : t > tAntes }
      : null;

  return (
    <div className="space-y-6">
      <header className="flex flex-wrap items-end justify-between gap-4">
        <div>
          <div className="text-xs text-tinta2">
            {bi.usuario.name || bi.usuario.login} · atualizado {haQuanto(bi.atualizadoEm)} ·{" "}
            <Link href={`/?p=${per}&forcar=1`} className="text-s1 hover:underline">atualizar agora</Link>
          </div>
          <h1 className="mt-1 text-3xl font-semibold tracking-tight">
            Qualidade da <span className="brilho">esteira</span>
          </h1>
        </div>
        <div className="flex items-center gap-3">
          <Chips atual={per} opcoes={Object.keys(PERIODOS)} href={(o) => `/?p=${o}`} />
          <Link href="/nova" className="botao-pri">＋ Nova esteira</Link>
        </div>
      </header>

      {bi.repos.length === 0 && (
        <div className="cartao p-10 text-center">
          <div className="text-lg font-semibold">Nenhuma esteira com portão de QA ainda</div>
          <p className="mt-2 text-tinta2">Escolha um repositório e a fábrica abre um PR com a esteira completa.</p>
          <Link href="/nova" className="botao-pri mt-6">＋ Criar a primeira esteira</Link>
        </div>
      )}

      <div className="grid gap-4 sm:grid-cols-2 xl:grid-cols-5">
        <Tile destaque rotulo="Portão aprovado" valor={t == null ? "—" : `${t.toFixed(0)}%`} delta={delta}
          sub={<span>{rods.length - barradas} de {rods.length} rodadas</span>} />
        <Tile rotulo="Rodadas barradas" valor={barradas} sub={<span>merge travado pelo QA</span>} />
        <Tile rotulo="Cenários aprovados" valor={mediaCen == null ? "—" : `${mediaCen.toFixed(1)}%`} sub={<span>última rodada, média</span>} />
        <Tile rotulo="Defeitos abertos" valor={defAbertos} sub={<span>{instaveis} teste(s) instável(is)</span>} />
        <Tile rotulo="Esteira verde" valor={concluidas ? `${Math.round((100 * verdes) / concluidas)}%` : "—"}
          sub={<span>{concluidas} execuções · média {minutos(duracaoMedia(exs))}</span>} />
      </div>

      <div className="grid gap-6 xl:grid-cols-3">
        <Cartao titulo={`Rodadas do portão por dia · ${dias} dias`} className="xl:col-span-2"
          acao={<Legenda itens={[{ nome: "Aprovadas", cor: "#338ced" }, { nome: "Barradas", cor: "#e76624" }]} />}>
          {rods.length ? <RodadasPorDia dias={porDia(rods, dias)} /> : <Vazio texto="Sem rodadas no período." />}
        </Cartao>
        <Cartao titulo="Por que o QA barrou">
          {mot.length === 0 ? (
            <Vazio texto="Nenhuma rodada barrada no período." />
          ) : (
            <ul className="space-y-3">
              {mot.map((m) => (
                <li key={m.codigo}>
                  <div className="mb-1 flex justify-between text-xs">
                    <span className="text-tinta">{m.nome}</span>
                    <span className="num font-semibold">{m.n}</span>
                  </div>
                  <div className="h-2 rounded-full bg-placa2">
                    <div className="h-2 rounded-full bg-s2" style={{ width: `${(100 * m.n) / maxMot}%` }} />
                  </div>
                </li>
              ))}
            </ul>
          )}
        </Cartao>
      </div>

      <div className="grid gap-6 xl:grid-cols-3">
        <Cartao titulo="Aprovação de cenários por rodada" className="xl:col-span-2"
          acao={series.length > 1 ? <Legenda itens={series.map((s) => ({ nome: s.nome, cor: s.cor }))} /> : null}>
          <LinhasPct series={series} />
          {topo.length < new Set(rods.map((r) => r.repo)).size && (
            <p className="mt-2 text-xs text-tinta3">Mostrando os 4 repositórios com mais rodadas no período.</p>
          )}
        </Cartao>
        <Cartao titulo="Testes que mais falham">
          {falham.length === 0 ? (
            <Vazio texto="Nenhuma falha no período." />
          ) : (
            <ul className="divide-y divide-linha">
              {falham.map((f) => (
                <li key={f.repo + f.teste} className="flex items-start justify-between gap-3 py-2.5">
                  <div className="min-w-0">
                    <div className="truncate font-mono text-xs text-tinta" title={f.teste}>{f.teste}</div>
                    <div className="text-[11px] text-tinta3">{curto(f.repo)}</div>
                  </div>
                  <span className="num shrink-0 rounded-md bg-s2/15 px-2 py-0.5 text-xs font-semibold text-[#f29a6b]">{f.n}×</span>
                </li>
              ))}
            </ul>
          )}
        </Cartao>
      </div>

      <div className="grid gap-6 xl:grid-cols-3">
        <Cartao titulo="Esteiras" className="xl:col-span-2">
          <div className="overflow-x-auto">
            <table className="w-full text-left">
              <thead className="text-[11px] uppercase tracking-wider text-tinta3">
                <tr className="border-b border-linha">
                  <th className="py-2 pr-4 font-semibold">Repositório</th>
                  <th className="py-2 pr-4 font-semibold">Portão</th>
                  <th className="py-2 pr-4 font-semibold">Últimas rodadas</th>
                  <th className="num py-2 pr-4 text-right font-semibold">Cenários</th>
                  <th className="num py-2 pr-4 text-right font-semibold">Aprovação</th>
                  <th className="num py-2 text-right font-semibold">Defeitos</th>
                </tr>
              </thead>
              <tbody className="divide-y divide-linha">
                {bi.repos.map((r) => {
                  const hist = bi.rodadas.filter((x) => x.repo === r.nome).slice(0, 14).reverse();
                  const u = r.ultima;
                  return (
                    <tr key={r.nome} className="group">
                      <td className="py-3 pr-4">
                        <Link href={`/r/${r.nome}`} className="font-semibold text-tinta group-hover:text-s1">{curto(r.nome)}</Link>
                        <div className="text-[11px] text-tinta3">{u ? `${u.branch} · ${haQuanto(u.em)}` : "aguardando a primeira rodada"}</div>
                      </td>
                      <td className="py-3 pr-4"><Selo pequeno aprovado={u ? u.aprovado : null} /></td>
                      <td className="py-3 pr-4">
                        <Trilha itens={hist.map((h) => ({ aprovado: h.aprovado, titulo: `${h.branch} · ${new Date(h.em).toLocaleString("pt-BR")} · ${h.aprovado ? "aprovado" : "barrado"}` }))} />
                      </td>
                      <td className="num py-3 pr-4 text-right">{u?.cenarios ?? "—"}</td>
                      <td className="num py-3 pr-4 text-right">{u?.taxaAprovacao == null ? "—" : `${u.taxaAprovacao.toFixed(1)}%`}</td>
                      <td className="num py-3 text-right">{u ? defeitos(u.defeitosAbertos) : "—"}</td>
                    </tr>
                  );
                })}
              </tbody>
            </table>
          </div>
          <p className="mt-3 text-[11px] text-tinta3">● aprovado · ◆ barrado (mais antiga à esquerda)</p>
        </Cartao>
        <Cartao titulo="Execuções da esteira">
          <ul className="divide-y divide-linha">
            {bi.execucoes.slice(0, 9).map((e) => (
              <li key={e.id} className="py-2.5">
                <a href={e.url} target="_blank" rel="noreferrer" className="block hover:opacity-80">
                  <div className="flex items-center justify-between gap-2">
                    <span className="truncate text-xs text-tinta">{e.titulo}</span>
                    <SeloCI conclusao={e.conclusao} status={e.status} />
                  </div>
                  <div className="text-[11px] text-tinta3">
                    {curto(e.repo)} · {e.pr ? `PR #${e.pr}` : e.branch} · {haQuanto(e.em)}
                    {e.duracaoS > 0 && ` · ${minutos(e.duracaoS)}`}
                  </div>
                </a>
              </li>
            ))}
            {bi.execucoes.length === 0 && <li className="py-6 text-center text-tinta3">Nenhuma execução ainda.</li>}
          </ul>
        </Cartao>
      </div>

      {bi.erros && bi.erros.length > 0 && (
        <details className="text-xs text-tinta3">
          <summary>{bi.erros.length} repositório(s) não puderam ser lidos</summary>
          <ul className="mt-2 list-disc pl-5">{bi.erros.map((e) => <li key={e}>{e}</li>)}</ul>
        </details>
      )}
    </div>
  );
}

function SemFabrica({ erro }: { erro: string }) {
  return (
    <div className="cartao mx-auto mt-16 max-w-xl p-8">
      <h1 className="text-lg font-semibold">BI desligado</h1>
      <p className="mt-2 text-tinta2">
        O painel precisa do <code>eqa servir</code> com acesso ao GitHub (login do <code>gh</code> ou <code>GITHUB_TOKEN</code>) e o mesmo{" "}
        <code>EQA_TOKEN</code> nos dois lados.
      </p>
      <pre className="mt-4 overflow-x-auto rounded-xl bg-placa2 p-3 text-xs text-tinta3">{erro}</pre>
    </div>
  );
}
