import type { Saude } from "@/lib/github";
import type { EstadoEtapa, EtapaJornada } from "@/components/jornada";

// as etapas da esteira na ordem em que o PR passa por elas, com o resultado da última execução
export function jornadaDe(s: Saude): EtapaJornada[] {
  const de = (js: Saude["etapas"]): { estado: EstadoEtapa; link?: string } => {
    if (js.length === 0) return { estado: "pulou" };
    const f = js.find((j) => j.resultado === "failure");
    if (f) return { estado: "falhou", link: f.url };
    if (js.some((j) => !j.resultado)) return { estado: "rodando", link: js.find((j) => !j.resultado)?.url };
    if (js.every((j) => j.resultado === "skipped")) return { estado: "pulou", link: js[0]?.url };
    return { estado: "ok", link: js[0]?.url };
  };
  const cat = (c: string) => de(s.etapas.filter((e) => e.categoria === c));
  const so = (n: string) => de(s.etapas.filter((e) => e.nome.toLowerCase() === `testes (${n})`));
  const dep = s.deploy;
  return [
    { titulo: "Pull request", sub: "a mudança entra por PR, nunca direto", icone: "⑂", fase: 0, estado: s.workflow ? "ok" : "sem", link: s.url },
    { titulo: "Build", sub: "compila, lint e dependências", icone: "⚙", fase: 0, ...cat("build") },
    { titulo: "Testes no Linux", sub: "a suíte de cada stack", icone: "🐧", fase: 1, ...so("linux") },
    { titulo: "Testes no Windows", sub: "o mesmo teste, outro sistema", icone: "⊞", fase: 1, ...so("windows") },
    { titulo: "Segurança do código", sub: "Trivy: dependências, segredos, config", icone: "🛡", fase: 2, ...cat("seguranca") },
    { titulo: "Imagens Docker", sub: "build + Trivy na imagem final", icone: "🐳", fase: 2, ...cat("imagem") },
    { titulo: "Promoção", sub: "pe: nada pula dev → hml → main", icone: "⇅", fase: 3, ...cat("promocao") },
    { titulo: "Portão de QA", sub: "testes viram evidência assinada", icone: "✔", fase: 3, ...cat("qa") },
    { titulo: "esteira-ok", sub: "verde = merge liberado", icone: "🔓", fase: 3, ...cat("final") },
    {
      titulo: "Produção", sub: dep ? `deploy ${dep.bloqueado ? "bloqueado" : dep.estado} · ${dep.ambiente}` : "deploy fora da esteira", icone: "🏁", fase: 3,
      estado: !dep ? "sem" : dep.estado === "success" ? "ok" : dep.bloqueado || dep.estado === "failure" || dep.estado === "error" ? "falhou" : "rodando",
      link: dep?.url,
    },
  ];
}
