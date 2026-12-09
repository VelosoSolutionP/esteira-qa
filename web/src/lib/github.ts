// Dados do GitHub e da fábrica, vindos da API do eqa (só no servidor: o token nunca vai ao navegador).
import "server-only";

export interface Motivo { codigo: string; mensagem: string; itens?: string[] }

export interface RodadaBI {
  repo: string;
  artefato: number;
  execucao: number;
  branch: string;
  sha: string;
  em: string;
  aprovado: boolean;
  veredito: string;
  barreiras: Motivo[] | null;
  avisos: Motivo[] | null;
  porStatus: Record<string, number>;
  taxaAprovacao: number | null;
  cobertura: number | null;
  defeitosAbertos: Record<string, number> | null;
  cenarios: number;
  instaveis: string[] | null;
  falhasSemTriagem: string[] | null;
  falhas: string[] | null;
  cabeca: string;
}

export interface ExecucaoCI {
  repo: string;
  id: number;
  branch: string;
  evento: string;
  status: string;
  conclusao: string;
  em: string;
  duracaoS: number;
  url: string;
  titulo: string;
  pr?: number;
}

export interface Etapa { nome: string; categoria: string; resultado: string; url: string }
export interface FonteVuln { onde: string; tipo: string; origem: string; criticas: number; altas: number; url: string }
export interface Saude {
  repo: string;
  workflow: boolean;
  rodando: boolean;
  branch: string;
  em: string;
  url: string;
  duracaoS: number;
  verde: boolean;
  etapas: Etapa[];
  seguranca: { criticas: number; altas: number; fontes: FonteVuln[]; verificacoes: number; verdes: number; pctVerde: number | null };
  deploy?: { estado: string; descricao: string; ambiente: string; url: string; bloqueado: boolean; falhos: number; vistos: number };
  execucoes: number;
  taxaVerde: number | null;
  indice: number;
  risco: "baixo" | "moderado" | "alto" | "critico";
  penalidades: { area: string; motivo: string; pontos: number }[];
  historico: { em: string; criticas: number; altas: number; verde: boolean }[];
  correcoes: number;
  horasMaquina: number;
  linguagem: string;
  privado: boolean;
  feitas: { sha: string; titulo: string; corpo: string; em: string; url: string }[];
  criacao?: { pr: number; url: string; estado: string; aberto: string; mesclado?: string };
  protecao: { regras: string[]; travado: boolean; branches: string[] };
  tempos: Record<string, number> | null;
  qa?: { aprovado: boolean; cenarios: number; aprovacao: number | null; cobertura: number | null; defeitos: number; instaveis: number; semTriagem: number; barreiras: string[]; avisos: string[] };
}

export interface PainelBI {
  usuario: { login: string; name: string; avatar_url: string };
  repos: { nome: string; url: string; privado: boolean; ultima?: RodadaBI }[];
  rodadas: RodadaBI[];
  execucoes: ExecucaoCI[];
  atualizadoEm: string;
  saude: Saude[];
  erros?: string[];
}

export interface RepoGH {
  nome: string;
  descricao: string;
  linguagem: string;
  privado: boolean;
  admin: boolean;
  atualizado: string;
  url: string;
  padrao: string;
  esteira: boolean;
  travavel: boolean;
  avatar: string;
}

export interface ReceitaInfo { nome: string; pilha: string; ferram: string; dir: string; formato: string; soLinux: boolean }

export interface Esteira {
  repo: string;
  pilhas: string[];
  receitas: ReceitaInfo[];
  sistemas: string[];
  semTestes: boolean;
  travavel: boolean;
  jobsZest: string[];
  jobs: string[];
  ci: string;
  qaIni: string;
  temQaIni: boolean;
  avisos: string[] | null;
  suportado: boolean;
  eqaCommit: string;
  peCommit: string;
}

export interface Check { name: string; status: string; conclusion: string | null; html_url: string }
export interface PR { number: number; html_url: string; state: string; merged: boolean; head: { ref: string; sha: string } }

const base = process.env.EQA_API_URL ?? "http://127.0.0.1:8160";
const cab = (): Record<string, string> => {
  const t = process.env.EQA_TOKEN;
  return t ? { Authorization: `Bearer ${t}` } : {};
};

export class ErroEqa extends Error {
  constructor(public status: number, msg: string) {
    super(msg);
  }
}

async function chamar<T>(metodo: "GET" | "POST", caminho: string, corpo?: unknown): Promise<T> {
  const r = await fetch(base + caminho, {
    method: metodo,
    headers: { ...cab(), ...(corpo ? { "Content-Type": "application/json" } : {}) },
    body: corpo ? JSON.stringify(corpo) : undefined,
    cache: "no-store",
  });
  const txt = await r.text();
  if (!r.ok) {
    let msg = txt.trim();
    try {
      msg = (JSON.parse(txt) as { erro?: string }).erro ?? msg;
    } catch {}
    throw new ErroEqa(r.status, msg || `eqa ${caminho}: ${r.status}`);
  }
  return JSON.parse(txt) as T;
}

export interface Problema {
  id: string;
  titulo: string;
  causa: string;
  onde: string;
  link?: string;
  trecho?: string[];
  auto: boolean;
  acao?: string;
  passos?: string[];
  pedeVercel?: boolean;
}

export interface Diagnostico {
  repo: string;
  verificado: string;
  execucoes: { id: number; name: string; head_branch: string; status: string; conclusion: string; html_url: string; display_title: string; created_at: string }[];
  rodando: number;
  deploy?: { vistos: number; falhos: number; estado: string; descricao: string; url: string; ambiente: string; semSucesso: boolean };
  problemas: Problema[];
}

export interface Correcao {
  mensagem: string;
  pr?: PR;
  commit?: string;
}

export const gh = {
  diagnostico: (repo: string) => chamar<Diagnostico>("GET", `/api/diagnostico?repo=${encodeURIComponent(repo)}`),
  conectarVercel: (token: string) => chamar<{ conta: string }>("POST", "/api/vercel/conectar", { token }),
  corrigirTudo: (repo: string) =>
    chamar<{ itens: { id: string; titulo: string; ok: boolean; mensagem: string; pr?: PR }[] }>("POST", "/api/diagnostico/corrigir-tudo", { repo }),
  corrigir: (repo: string, id: string) => chamar<Correcao>("POST", "/api/diagnostico/corrigir", { repo, id }),
  bi: (forcar = false) => chamar<PainelBI>("GET", `/api/bi${forcar ? "?forcar=1" : ""}`),
  repos: () => chamar<RepoGH[]>("GET", "/api/github/repos"),
  previa: (repo: string, sistemas: string[]) => chamar<Esteira>("POST", "/api/esteira/previa", { repo, sistemas }),
  criar: (repo: string, sistemas: string[]) => chamar<{ pr: PR; esteira: Esteira }>("POST", "/api/esteira/criar", { repo, sistemas }),
  proteger: (repo: string) => chamar<{ passos: { acao: string; alvo: string }[] }>("POST", "/api/esteira/proteger", { repo }),
  pr: (repo: string, numero?: number) =>
    chamar<{ pr: PR | null; checks?: Check[] }>("GET", `/api/esteira/pr?repo=${encodeURIComponent(repo)}${numero ? `&numero=${numero}` : ""}`),
};

export const fabricaLigada = async () => {
  try {
    await chamar("GET", "/api/eu");
    return true;
  } catch {
    return false;
  }
};
