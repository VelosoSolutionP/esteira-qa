import Link from "next/link";
import { gh, type PainelBI } from "@/lib/github";
import { PERIODOS, curto, defeitos, duracaoMedia, haQuanto, maisFalham, minutos, motivos, noPeriodo, porDia, taxa, type Periodo } from "@/lib/agregar";
import { Cartao, Chips, Selo, SeloCI, Trilha } from "@/components/bi";
import { Legenda, LinhasPct, RodadasPorDia, Vazio } from "@/components/graficos";
import { corSerie } from "@/lib/cores";
import { AREAS, BarraPerdas, BarraVulns, CATEGORIAS, CRITERIOS_QA, CelulaEtapa, HistoricoVulns, Indice, Medidor, SeloRisco, corIndice } from "@/components/saude";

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

  // ---- saúde das esteiras (a esteira inteira, não só o portão) ----
  const sd = bi.saude ?? [];
  const comEsteira = sd.filter((x) => x.workflow);
  const indiceMedio = sd.length ? Math.round(sd.reduce((t, x) => t + x.indice, 0) / sd.length) : null;
  const porRisco = (["critico", "alto", "moderado", "baixo"] as const).map((r) => ({ r, n: sd.filter((x) => x.risco === r).length }));
  const verdesAgora = comEsteira.filter((x) => x.verde).length;
  const rodandoAgora = comEsteira.filter((x) => x.rodando).length;
  const segVer = sd.reduce((t, x) => t + x.seguranca.verificacoes, 0);
  const segOk = sd.reduce((t, x) => t + x.seguranca.verdes, 0);
  const vC = sd.reduce((t, x) => t + x.seguranca.criticas, 0);
  const vH = sd.reduce((t, x) => t + x.seguranca.altas, 0);
  const comDeploy = sd.filter((x) => x.deploy);
  const deployRuim = comDeploy.filter((x) => x.deploy && (x.deploy.estado === "failure" || x.deploy.estado === "error"));
  const cenTot = sd.reduce((t, x) => t + (x.qa?.cenarios ?? 0), 0);
  const cenOk = sd.reduce((t, x) => t + (x.qa?.aprovacao != null ? (x.qa.aprovacao * x.qa.cenarios) / 100 : 0), 0);
  const escalaPerda = Math.max(1, ...sd.map((x) => x.penalidades.reduce((t, p) => t + p.pontos, 0)));
  const escalaVuln = Math.max(1, ...sd.map((x) => x.seguranca.criticas + x.seguranca.altas));
  const fontes = sd.flatMap((x) => x.seguranca.fontes.map((f) => ({ ...f, repo: x.repo }))).sort((a, b) => b.criticas - a.criticas || b.altas - a.altas);
  const comQA = sd.filter((x) => x.qa);

  // ---- benefícios: o que a esteira entregou ----
  const tot = (p: { criticas: number; altas: number }) => p.criticas + p.altas;
  const antesDepois = sd
    .filter((x) => x.historico.length > 0)
    .map((x) => {
      const pico = Math.max(...x.historico.map(tot));
      const agora = tot(x.seguranca);
      return { x, pico, agora, eliminadas: Math.max(0, pico - agora) };
    });
  const eliminadas = antesDepois.reduce((t, a) => t + a.eliminadas, 0);
  const encontradas = antesDepois.reduce((t, a) => t + a.pico, 0);
  const limpas = antesDepois.filter((a) => a.pico > 0 && a.agora === 0).length;
  const testesExec = rods.reduce((t, r) => t + (r.cenarios ?? 0), 0);
  const correcoes = sd.reduce((t, x) => t + (x.feitas?.length ?? x.correcoes), 0);
  // execuções da própria esteira (não do CI antigo), as mesmas do "Verde 30d" de cada linha
  const execAuto = sd.reduce((t, x) => t + x.execucoes, 0);
  const execVerdes = sd.reduce((t, x) => t + ((x.taxaVerde ?? 0) * x.execucoes) / 100, 0);
  const horas = sd.reduce((t, x) => t + x.horasMaquina, 0);
  const escalaHist = Math.max(1, ...antesDepois.map((a) => a.pico));

  return (
    <div className="space-y-6">
      <header className="flex flex-wrap items-end justify-between gap-4">
        <div>
          <div className="text-xs text-tinta2">
            {bi.usuario.name || bi.usuario.login} · atualizado {haQuanto(bi.atualizadoEm)} ·{" "}
            <Link href={`/?p=${per}&forcar=1`} className="text-s1 hover:underline">atualizar agora</Link>
          </div>
          <h1 className="mt-1 text-3xl font-semibold tracking-tight">
            Saúde das <span className="brilho">esteiras</span>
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

      {sd.length > 0 && (
        <>
          <section className="cartao relative overflow-hidden p-6">
            <div className="pointer-events-none absolute -left-20 -top-24 h-64 w-64 rounded-full bg-s3/15 blur-3xl" />
            <div className="flex flex-wrap items-baseline justify-between gap-2">
              <h2 className="cartao-titulo">O que a esteira entregou · {dias} dias</h2>
              <span className="text-[11px] text-tinta3">números tirados das execuções, dos logs de segurança e das rodadas do portão</span>
            </div>
            <div className="mt-5 grid gap-6 sm:grid-cols-2 lg:grid-cols-3 2xl:grid-cols-6">
              <Beneficio valor={eliminadas} rotulo="vulnerabilidades eliminadas"
                sub={encontradas ? `de ${encontradas} encontradas · ${limpas} esteira(s) zeradas` : "nenhuma encontrada"} cor="#53c556" />
              <Beneficio valor={barradas} rotulo="merges barrados pelo QA" sub="código com teste falhando que não entrou" cor="#f29a6b" />
              <Beneficio valor={testesExec.toLocaleString("pt-BR")} rotulo="testes executados com evidência" sub={`${rods.length} rodadas do portão · Linux e Windows`} cor="#338ced" />
              <Beneficio valor={correcoes} rotulo="correções automáticas aplicadas" sub="imagens, dependências e esteira, pelo Corrigir" cor="#00a888" />
              <Beneficio valor={execAuto} rotulo="execuções automáticas" sub={`${horas.toFixed(1)} h de máquina · média ${minutos(duracaoMedia(exs))}`} cor="#d28e05" />
              <Beneficio valor={`${comEsteira.length}/${sd.length}`} rotulo="repositórios com esteira padrão" sub="build, segurança, imagens, promoção e QA iguais em todos" cor="#e8eaf0" />
            </div>
            {antesDepois.some((a) => a.pico > 0) && (
              <div className="mt-6 border-t border-linha pt-5">
                <div className="mb-3 flex flex-wrap items-center justify-between gap-2">
                  <h3 className="cartao-titulo">Vulnerabilidades por execução · antes e agora</h3>
                  <Legenda itens={[{ nome: "Crítica", cor: "#dc3c3d" }, { nome: "Alta", cor: "#e76624" }, { nome: "Zerada", cor: "#0aac23" }]} />
                </div>
                <div className="grid gap-x-8 gap-y-4 md:grid-cols-2 xl:grid-cols-3">
                  {antesDepois.filter((a) => a.pico > 0 || a.x.historico.length > 1).map((a) => (
                    <div key={a.x.repo} className="flex items-end justify-between gap-4">
                      <div className="min-w-0">
                        <div className="truncate text-xs font-semibold text-tinta">{curto(a.x.repo)}</div>
                        <div className="num mt-0.5 text-[11px] text-tinta2">
                          pico <b className="text-tinta">{a.pico}</b> → agora <b style={{ color: a.agora === 0 ? "#53c556" : "#f29a6b" }}>{a.agora}</b>
                          {a.pico > 0 && <span className="text-tinta3"> · −{Math.round((100 * a.eliminadas) / a.pico)}%</span>}
                        </div>
                      </div>
                      <HistoricoVulns pontos={a.x.historico} escala={escalaHist} />
                    </div>
                  ))}
                </div>
              </div>
            )}
          </section>

          <div className="grid gap-4 xl:grid-cols-[1.2fr_2fr]">
            <section className="cartao relative overflow-hidden p-6 ring-1 ring-s1/30">
              <div className="pointer-events-none absolute -right-16 -top-16 h-48 w-48 rounded-full bg-s1/15 blur-3xl" />
              <div className="cartao-titulo">Índice de saúde · média das esteiras</div>
              <div className="mt-3 flex items-end gap-3">
                <span className="num text-6xl font-semibold leading-none tracking-tight" style={{ color: corIndice(indiceMedio ?? 0) }}>{indiceMedio ?? "—"}</span>
                <span className="mb-1 text-tinta2">de 100</span>
              </div>
              <p className="mt-2 text-xs text-tinta2">
                Segurança, esteira, QA e entrega somados; cada ponto perdido tem motivo no mapa abaixo.
              </p>
              <div className="mt-5 flex h-3 gap-[2px] overflow-hidden rounded-full">
                {porRisco.filter((x) => x.n > 0).map((x) => (
                  <span key={x.r} title={`${x.n} esteira(s) com risco ${x.r}`} style={{ flex: x.n, background: { critico: "#dc3c3d", alto: "#e76624", moderado: "#d28e05", baixo: "#0aac23" }[x.r] }} />
                ))}
              </div>
              <div className="mt-2 flex flex-wrap gap-x-4 gap-y-1 text-[11px] text-tinta2">
                {porRisco.map((x) => (
                  <span key={x.r} className="inline-flex items-center gap-1.5">
                    <SeloRisco risco={x.r} /> <span className="num font-semibold text-tinta">{x.n}</span>
                  </span>
                ))}
              </div>
            </section>
            <div className="grid gap-4 sm:grid-cols-2 xl:grid-cols-3">
              <section className="cartao p-5">
                <Medidor pct={comEsteira.length ? (100 * verdesAgora) / comEsteira.length : null} rotulo="Esteiras verdes agora"
                  sub={<>{verdesAgora} de {comEsteira.length}{rodandoAgora ? ` · ${rodandoAgora} rodando` : ""}</>} />
              </section>
              <section className="cartao p-5">
                <Medidor pct={segVer ? (100 * segOk) / segVer : null} rotulo="Verificações de segurança verdes"
                  sub={<><span className="text-[#f07a7a]">{vC} crítica(s)</span> · <span className="text-[#f29a6b]">{vH} alta(s)</span></>} />
              </section>
              <section className="cartao p-5">
                <Medidor pct={t} rotulo={`Portão de QA aprovado · ${dias}d`} sub={<>{rods.length - barradas} de {rods.length} rodadas{delta ? ` · ${delta.texto}` : ""}</>} />
              </section>
              <section className="cartao p-5">
                <Medidor pct={cenTot ? (100 * cenOk) / cenTot : null} rotulo="Cenários de teste aprovados"
                  sub={<>{Math.round(cenOk)} de {cenTot} na última rodada de cada esteira</>} />
              </section>
              <section className="cartao p-5">
                <Medidor pct={execAuto ? (100 * execVerdes) / execAuto : null} rotulo="Execuções da esteira verdes · 30d"
                  sub={<>{Math.round(execVerdes)} de {execAuto} execuções da esteira</>} />
              </section>
              <section className="cartao p-5">
                <Medidor pct={comDeploy.length ? (100 * (comDeploy.length - deployRuim.length)) / comDeploy.length : null} rotulo="Deploys saudáveis"
                  sub={comDeploy.length ? <>{deployRuim.length ? <span className="text-[#f07a7a]">{deployRuim.length} bloqueado(s)/falhando</span> : "todos ok"} de {comDeploy.length}</> : "nenhum deploy publicado"} />
              </section>
            </div>
          </div>

          <Cartao titulo="Mapa de risco · última execução de cada esteira"
            acao={<span className="text-[11px] text-tinta3">✓ passou · ✕ falhou (nº de jobs) · – não se aplica · ◌ rodando · clique para abrir o job</span>}>
            <div className="overflow-x-auto">
              <table className="w-full text-left">
                <thead className="text-[11px] uppercase tracking-wider text-tinta3">
                  <tr className="border-b border-linha">
                    <th className="py-2 pr-4 font-semibold">Esteira</th>
                    <th className="py-2 pr-4 font-semibold">Saúde</th>
                    <th className="py-2 pr-4 font-semibold">Risco</th>
                    {CATEGORIAS.map((c) => (
                      <th key={c.id} className="py-2 pr-2 text-center font-semibold" title={c.dica}>{c.nome}</th>
                    ))}
                    <th className="num py-2 pr-4 text-right font-semibold">Vulns C/A</th>
                    <th className="num py-2 pr-4 text-right font-semibold">Testes</th>
                    <th className="py-2 pr-4 font-semibold">Deploy</th>
                    <th className="num py-2 text-right font-semibold">Verde 30d</th>
                  </tr>
                </thead>
                <tbody className="divide-y divide-linha">
                  {sd.map((x) => (
                    <tr key={x.repo} className="group align-middle">
                      <td className="py-3 pr-4">
                        <Link href={`/r/${x.repo}`} className="font-semibold text-tinta group-hover:text-s1">{curto(x.repo)}</Link>
                        <div className="text-[11px] text-tinta3">
                          {x.workflow ? <a href={x.url} target="_blank" rel="noreferrer" className="hover:underline">{x.branch} · {haQuanto(x.em)}</a> : "sem esteira ainda"}
                        </div>
                      </td>
                      <td className="py-3 pr-4"><Indice valor={x.indice} /></td>
                      <td className="py-3 pr-4"><SeloRisco risco={x.risco} /></td>
                      {CATEGORIAS.map((c) => (
                        <td key={c.id} className="py-3 pr-2 text-center"><CelulaEtapa s={x} cat={c.id} /></td>
                      ))}
                      <td className="num py-3 pr-4 text-right">
                        {x.seguranca.criticas + x.seguranca.altas === 0 ? (
                          <span className="text-tinta3">0</span>
                        ) : (
                          <span><span className="font-semibold text-[#f07a7a]">{x.seguranca.criticas}</span><span className="text-tinta3"> / </span><span className="font-semibold text-[#f29a6b]">{x.seguranca.altas}</span></span>
                        )}
                      </td>
                      <td className="num py-3 pr-4 text-right">
                        {x.qa ? (
                          <span title={`${x.qa.cenarios} cenário(s) na última rodada`}>
                            {x.qa.aprovacao == null ? "—" : `${x.qa.aprovacao.toFixed(1)}%`}<span className="text-tinta3"> · {x.qa.cenarios}</span>
                          </span>
                        ) : <span className="text-tinta3">sem rodada</span>}
                      </td>
                      <td className="py-3 pr-4 text-xs">
                        {!x.deploy ? <span className="text-tinta3">—</span> : x.deploy.estado === "success" ? (
                          <a href={x.deploy.url} target="_blank" rel="noreferrer" className="font-semibold text-[#53c556] hover:underline">✓ {x.deploy.ambiente}</a>
                        ) : (
                          <a href={x.deploy.url} target="_blank" rel="noreferrer" className="font-semibold text-[#f07a7a] hover:underline" title={x.deploy.descricao}>
                            ✕ {x.deploy.bloqueado ? "bloqueado" : x.deploy.estado} · {x.deploy.ambiente}
                          </a>
                        )}
                      </td>
                      <td className="num py-3 text-right">{x.taxaVerde == null ? "—" : `${x.taxaVerde.toFixed(0)}%`}<span className="text-tinta3"> · {x.execucoes}</span></td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          </Cartao>

          <div className="grid gap-6 xl:grid-cols-2">
            <Cartao titulo="Onde a saúde cai · pontos perdidos por área" acao={<Legenda itens={AREAS.map((a) => ({ nome: a.nome, cor: a.cor }))} />}>
              <ul className="space-y-3.5">
                {sd.map((x) => {
                  const perdido = x.penalidades.reduce((t, p) => t + p.pontos, 0);
                  return (
                    <li key={x.repo}>
                      <div className="mb-1 flex items-baseline justify-between gap-3 text-xs">
                        <span className="font-semibold text-tinta">{curto(x.repo)}</span>
                        <span className="num text-tinta2">{perdido ? `−${perdido}` : "nada a apontar"}</span>
                      </div>
                      {perdido > 0 ? <BarraPerdas s={x} escala={escalaPerda} /> : <div className="h-3 w-full rounded-full bg-ok/10" />}
                      {x.penalidades.length > 0 && (
                        <div className="mt-1 text-[11px] leading-relaxed text-tinta3">
                          {x.penalidades.slice(0, 3).map((p) => `−${p.pontos} ${p.motivo}`).join(" · ")}
                        </div>
                      )}
                    </li>
                  );
                })}
              </ul>
            </Cartao>
            <Cartao titulo="Vulnerabilidades corrigíveis abertas" acao={<Legenda itens={[{ nome: "Crítica", cor: "#dc3c3d" }, { nome: "Alta", cor: "#e76624" }]} />}>
              <ul className="space-y-3.5">
                {sd.map((x) => (
                  <li key={x.repo}>
                    <div className="mb-1 flex items-baseline justify-between gap-3 text-xs">
                      <span className="font-semibold text-tinta">{curto(x.repo)}</span>
                      <span className="num">
                        {x.seguranca.criticas + x.seguranca.altas === 0 ? (
                          <span className="text-[#53c556]">✓ limpo</span>
                        ) : (
                          <><span className="font-semibold text-[#f07a7a]">{x.seguranca.criticas} crít.</span> · <span className="font-semibold text-[#f29a6b]">{x.seguranca.altas} altas</span></>
                        )}
                      </span>
                    </div>
                    {x.seguranca.criticas + x.seguranca.altas > 0 ? <BarraVulns c={x.seguranca.criticas} h={x.seguranca.altas} escala={escalaVuln} /> : <div className="h-3 w-full rounded-full bg-ok/10" />}
                  </li>
                ))}
              </ul>
              <p className="mt-4 text-[11px] text-tinta3">
                Trivy no código e nas imagens (só o que tem versão corrigida), npm audit, gosec e govulncheck. O menu <Link href="/corrigir" className="text-s1 hover:underline">Corrigir</Link> resolve a maior parte sozinho.
              </p>
            </Cartao>
          </div>

          <div className="grid gap-6 xl:grid-cols-3">
            <Cartao titulo="O que o portão de QA verifica" className="xl:col-span-2"
              acao={<span className="text-[11px] text-tinta3">✓ ok · ✕ barrou · ! aviso · · sem rodada</span>}>
              <div className="overflow-x-auto">
                <table className="w-full text-left">
                  <thead className="text-[11px] uppercase tracking-wider text-tinta3">
                    <tr className="border-b border-linha">
                      <th className="py-2 pr-4 font-semibold">Critério</th>
                      {sd.map((x) => <th key={x.repo} className="py-2 pr-2 text-center font-semibold normal-case tracking-normal">{curto(x.repo)}</th>)}
                    </tr>
                  </thead>
                  <tbody className="divide-y divide-linha">
                    {CRITERIOS_QA.map((c) => (
                      <tr key={c.nome}>
                        <td className="py-2.5 pr-4">
                          <div className="font-semibold text-tinta">{c.nome}</div>
                          <div className="text-[11px] text-tinta3">{c.o_que}</div>
                        </td>
                        {sd.map((x) => {
                          const q = x.qa;
                          const barrou = q?.barreiras.some((b) => c.codigos.includes(b));
                          const avisou = q?.avisos.some((b) => c.codigos.includes(b));
                          return (
                            <td key={x.repo} className="py-2.5 pr-2 text-center text-sm font-bold">
                              {!q ? <span className="text-tinta3">·</span> : barrou ? <span className="text-[#f07a7a]" title="barrou a última rodada">✕</span> : avisou ? <span className="text-[#e6b04a]" title="aviso na última rodada">!</span> : <span className="text-[#53c556]" title="ok na última rodada">✓</span>}
                            </td>
                          );
                        })}
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
              <p className="mt-3 text-[11px] text-tinta3">
                Os limites (defeitos por severidade, aprovação e cobertura mínimas, se falha sem triagem barra) ficam no <span className="font-mono">qa.ini</span> de cada repositório. Testes de {comQA.length} esteira(s) com rodada.
              </p>
            </Cartao>
            <Cartao titulo="Origem das vulnerabilidades">
              {fontes.length === 0 ? (
                <Vazio texto="Nenhuma vulnerabilidade corrigível aberta." />
              ) : (
                <ul className="divide-y divide-linha">
                  {fontes.slice(0, 10).map((f) => (
                    <li key={f.repo + f.onde + f.tipo} className="py-2.5">
                      <a href={f.url} target="_blank" rel="noreferrer" className="block hover:opacity-80">
                        <div className="flex items-center justify-between gap-2 text-xs">
                          <span className="truncate font-semibold text-tinta">{f.onde}</span>
                          <span className="num shrink-0"><span className="text-[#f07a7a]">{f.criticas}</span> / <span className="text-[#f29a6b]">{f.altas}</span></span>
                        </div>
                        <div className="text-[11px] text-tinta3">{curto(f.repo)} · {f.tipo} · {f.origem}</div>
                      </a>
                    </li>
                  ))}
                </ul>
              )}
            </Cartao>
          </div>
        </>
      )}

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
        <Cartao titulo="Histórico do portão de QA" className="xl:col-span-2">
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

function Beneficio({ valor, rotulo, sub, cor }: { valor: React.ReactNode; rotulo: string; sub: string; cor: string }) {
  return (
    <div>
      <div className="num text-4xl font-semibold leading-none tracking-tight" style={{ color: cor }}>{valor}</div>
      <div className="mt-2 text-xs font-semibold text-tinta">{rotulo}</div>
      <div className="mt-0.5 text-[11px] leading-snug text-tinta3">{sub}</div>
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
