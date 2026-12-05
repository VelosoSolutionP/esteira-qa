import Link from "next/link";
import { gh } from "@/lib/github";
import { curto, defeitos, duracaoMedia, haQuanto, minutos, nomeBarreira, porDia, taxa } from "@/lib/agregar";
import { Cartao, Selo, SeloCI, Tile } from "@/components/bi";
import { Legenda, LinhasPct, RodadasPorDia, Vazio } from "@/components/graficos";

export const dynamic = "force-dynamic";

const nomeVeredito: Record<string, string> = {
  sem_evidencia: "Sem evidência", nao_pronto: "Não pronto", pronto_com_ressalvas: "Pronto com ressalvas", pronto: "Pronto",
};

export default async function RepoBI({ params }: { params: Promise<{ dono: string; nome: string }> }) {
  const { dono, nome } = await params;
  const repo = `${decodeURIComponent(dono)}/${decodeURIComponent(nome)}`;
  const bi = await gh.bi();
  const rods = bi.rodadas.filter((r) => r.repo === repo);
  const exs = bi.execucoes.filter((e) => e.repo === repo);
  const info = bi.repos.find((r) => r.nome === repo);
  const u = rods[0];
  const t = taxa(rods);

  return (
    <div className="space-y-6">
      <header className="flex flex-wrap items-end justify-between gap-4">
        <div>
          <div className="text-xs text-tinta2"><Link href="/" className="hover:text-tinta">Visão geral</Link> / {repo.split("/")[0]}</div>
          <h1 className="mt-1 flex items-center gap-3 text-3xl font-semibold tracking-tight">
            {curto(repo)} <Selo aprovado={u ? u.aprovado : null} />
          </h1>
        </div>
        <div className="flex gap-2">
          {info && <a href={info.url} target="_blank" rel="noreferrer" className="botao-sec">GitHub ↗</a>}
          <Link href={`/nova?repo=${encodeURIComponent(repo)}`} className="botao-sec">Esteira e proteção</Link>
        </div>
      </header>

      <div className="grid gap-4 sm:grid-cols-2 xl:grid-cols-4">
        <Tile destaque rotulo="Portão aprovado" valor={t == null ? "—" : `${t.toFixed(0)}%`} sub={<span>{rods.length} rodada(s) guardadas</span>} />
        <Tile rotulo="Veredito atual" valor={<span className="text-2xl">{u ? nomeVeredito[u.veredito] ?? u.veredito : "—"}</span>}
          sub={u && <span>{u.branch} · {haQuanto(u.em)}</span>} />
        <Tile rotulo="Cenários" valor={u?.cenarios ?? "—"}
          sub={u && <span>{u.taxaAprovacao == null ? "—" : `${u.taxaAprovacao.toFixed(1)}%`} aprovados · {defeitos(u.defeitosAbertos)} defeito(s)</span>} />
        <Tile rotulo="Duração da esteira" valor={minutos(duracaoMedia(exs))} sub={<span>média de {exs.filter((e) => e.duracaoS > 0).length} execuções</span>} />
      </div>

      <div className="grid gap-6 xl:grid-cols-2">
        <Cartao titulo="Rodadas por dia · 30 dias" acao={<Legenda itens={[{ nome: "Aprovadas", cor: "#338ced" }, { nome: "Barradas", cor: "#e76624" }]} />}>
          {rods.length ? <RodadasPorDia dias={porDia(rods, 30)} altura={200} /> : <Vazio texto="Sem rodadas ainda." />}
        </Cartao>
        <Cartao titulo="Aprovação de cenários por rodada">
          <LinhasPct altura={200} series={[{ nome: curto(repo), cor: "#338ced",
            pontos: rods.filter((r) => r.taxaAprovacao != null).map((r) => ({ t: Date.parse(r.em), v: r.taxaAprovacao as number, rotulo: r.branch })) }]} />
        </Cartao>
      </div>

      <Cartao titulo="Rodadas do portão">
        {rods.length === 0 && <Vazio texto="Quando a esteira rodar, cada rodada do portão aparece aqui." />}
        <ul className="divide-y divide-linha">
          {rods.map((r) => (
            <li key={r.artefato} className="grid gap-3 py-4 md:grid-cols-[140px_1fr_auto]">
              <div>
                <Selo pequeno aprovado={r.aprovado} />
                <div className="mt-1.5 text-[11px] text-tinta3">{new Date(r.em).toLocaleString("pt-BR", { dateStyle: "short", timeStyle: "short" })}</div>
              </div>
              <div className="min-w-0">
                <div className="text-sm">
                  <span className="font-mono text-tinta">{r.branch}</span>
                  <span className="text-tinta3"> · {r.sha.slice(0, 7)} · {r.cenarios} cenários · {r.porStatus?.passou ?? 0} passaram · {r.porStatus?.falhou ?? 0} falharam</span>
                </div>
                {(r.barreiras ?? []).map((b) => (
                  <div key={b.codigo} className="mt-1.5 text-xs text-[#f29a6b]">
                    ✕ <b>{nomeBarreira[b.codigo] ?? b.codigo}</b>: {b.mensagem}
                    {b.itens && b.itens.length > 0 && <span className="text-tinta3"> ({b.itens.slice(0, 4).join(", ")}{b.itens.length > 4 ? "…" : ""})</span>}
                  </div>
                ))}
                {(r.falhas ?? []).length > 0 && (
                  <div className="mt-1.5 flex flex-wrap gap-1.5">
                    {(r.falhas ?? []).slice(0, 6).map((f) => (
                      <span key={f} className="rounded-md bg-placa2 px-2 py-0.5 font-mono text-[11px] text-tinta2">{f}</span>
                    ))}
                  </div>
                )}
              </div>
              <a className="self-start text-xs text-s1 hover:underline" target="_blank" rel="noreferrer"
                href={`https://github.com/${repo}/actions/runs/${r.execucao}`}>execução e relatório ↗</a>
            </li>
          ))}
        </ul>
      </Cartao>

      <Cartao titulo="Execuções da esteira">
        <ul className="divide-y divide-linha">
          {exs.slice(0, 15).map((e) => (
            <li key={e.id} className="flex items-center justify-between gap-3 py-2.5">
              <a href={e.url} target="_blank" rel="noreferrer" className="min-w-0 hover:opacity-80">
                <div className="truncate text-sm">{e.titulo}</div>
                <div className="text-[11px] text-tinta3">{e.pr ? `PR #${e.pr}` : e.branch} · {e.evento} · {haQuanto(e.em)}{e.duracaoS > 0 && ` · ${minutos(e.duracaoS)}`}</div>
              </a>
              <SeloCI conclusao={e.conclusao} status={e.status} />
            </li>
          ))}
        </ul>
      </Cartao>
    </div>
  );
}
