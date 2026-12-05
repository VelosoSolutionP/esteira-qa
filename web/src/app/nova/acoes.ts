"use server";

import { gh, type Check, type Esteira, type PR } from "@/lib/github";

type R<T> = { ok: true; dados: T } | { ok: false; erro: string };
const nome = /^[A-Za-z0-9_.-]{1,100}\/[A-Za-z0-9_.-]{1,100}$/;

async function tentar<T>(f: () => Promise<T>): Promise<R<T>> {
  try {
    return { ok: true, dados: await f() };
  } catch (e) {
    return { ok: false, erro: (e as Error).message };
  }
}

const SISTEMAS = ["linux", "windows", "macos"];
const limpar = (s: string[]) => s.filter((x) => SISTEMAS.includes(x));

export async function previa(repo: string, sistemas: string[]): Promise<R<Esteira>> {
  if (!nome.test(repo)) return { ok: false, erro: "repositório inválido" };
  return tentar(() => gh.previa(repo, limpar(sistemas)));
}

export async function criar(repo: string, sistemas: string[]): Promise<R<{ pr: PR; esteira: Esteira }>> {
  if (!nome.test(repo)) return { ok: false, erro: "repositório inválido" };
  return tentar(() => gh.criar(repo, limpar(sistemas)));
}

export async function proteger(repo: string): Promise<R<{ passos: { acao: string; alvo: string }[] }>> {
  if (!nome.test(repo)) return { ok: false, erro: "repositório inválido" };
  return tentar(() => gh.proteger(repo));
}

export async function situacaoPR(repo: string): Promise<R<{ pr: PR | null; checks?: Check[] }>> {
  if (!nome.test(repo)) return { ok: false, erro: "repositório inválido" };
  return tentar(() => gh.pr(repo));
}
