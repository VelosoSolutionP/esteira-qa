// Só roda no servidor: o token da API do eqa nunca vai para o navegador.
import "server-only";

export type Status = "passou" | "falhou" | "bloqueado" | "pulado" | "nao_executado";

export interface Resumo {
  id: string;
  titulo: string;
  branch?: string;
  commit?: string;
  criadaEm: string;
  veredito: string;
  aprovado: boolean;
  integra: boolean;
  porStatus: Record<Status, number>;
  taxaAprovacao: number | null;
  cobertura: number | null;
  defeitosAbertos: Record<string, number>;
  cenarios: number;
  cabeca: string;
}

export interface Projeto {
  nome: string;
  rodadas: number;
  ultima?: Resumo;
}

export interface Evidencia {
  nome: string;
  sha256: string;
  bytes: number;
  tipo?: string;
  caminho: string;
}

export interface Execucao {
  id: string;
  cenarioId: string;
  status: Status;
  config?: string;
  executor: string;
  duracaoMs?: number;
  notas?: string;
  instavel?: boolean;
  evidencias?: Evidencia[];
  em: string;
}

export interface Achado {
  id: string;
  tipo: string;
  titulo: string;
  severidade?: string;
  prioridade?: string;
  justSeveridade?: string;
  justPrioridade?: string;
  esperado?: string;
  obtido?: string;
  seguranca?: boolean;
  cenarioIds?: string[];
  aberto: boolean;
  motivoFechamento?: string;
}

export interface Motivo {
  codigo: string;
  mensagem: string;
  itens?: string[];
}

export interface Detalhe {
  estado: {
    rodada: { id: string; titulo: string; branch?: string; commit?: string; criadaEm: string; ambiente?: string };
    execucoes: Execucao[] | null;
    achados: Achado[] | null;
  };
  decisao: {
    aprovado: boolean;
    barreiras: Motivo[];
    avisos: Motivo[];
    metricas: {
      veredito: string;
      cabeca: string;
      totais: { cenarios: number; evidencias: number; execucoes: number };
      porStatus: Record<Status, number>;
      taxaAprovacao: number | null;
      cobertura: number | null;
      defeitosAbertos: Record<string, number>;
      requisitos: { id: string; texto: string; cenarios: string[]; situacao: string }[] | null;
      cenarios: {
        id: string;
        titulo: string;
        camada?: string;
        status: Status;
        porConfig?: Record<string, Status>;
        achados?: string[];
      }[] | null;
    };
  };
  auditoria: { codigo: string; mensagem: string }[];
}

const base = process.env.EQA_API_URL ?? "http://127.0.0.1:8160";

function cabecalhos(): HeadersInit {
  const t = process.env.EQA_TOKEN;
  return t ? { Authorization: `Bearer ${t}` } : {};
}

async function obter<T>(caminho: string): Promise<T> {
  const r = await fetch(base + caminho, { headers: cabecalhos(), cache: "no-store" });
  if (!r.ok) throw new Error(`eqa ${caminho}: ${r.status}`);
  return (await r.json()) as T;
}

export const api = {
  projetos: () => obter<Projeto[]>("/api/projetos"),
  rodadas: (p: string) => obter<Resumo[]>(`/api/projetos/${encodeURIComponent(p)}/rodadas`),
  rodada: (p: string, id: string) =>
    obter<Detalhe>(`/api/projetos/${encodeURIComponent(p)}/rodadas/${encodeURIComponent(id)}`),
  evidencia: (p: string, xx: string, arq: string) =>
    fetch(`${base}/api/projetos/${encodeURIComponent(p)}/evidencias/${encodeURIComponent(xx)}/${encodeURIComponent(arq)}`, {
      headers: cabecalhos(),
      cache: "no-store",
    }),
};

export const nomeVeredito: Record<string, string> = {
  sem_evidencia: "Sem evidência",
  nao_pronto: "Não pronto",
  pronto_com_ressalvas: "Pronto com ressalvas",
  pronto: "Pronto",
};

export const pct = (v: number | null | undefined) => (v == null ? "—" : `${v.toFixed(1)}%`);
