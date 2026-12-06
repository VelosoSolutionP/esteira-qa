"use server";

import { gh, type Correcao } from "@/lib/github";

const nome = /^[A-Za-z0-9_.-]{1,100}\/[A-Za-z0-9_.-]{1,100}$/;

export async function corrigir(repo: string, id: string): Promise<{ ok: true; dados: Correcao } | { ok: false; erro: string }> {
  if (!nome.test(repo) || !id || id.length > 300) return { ok: false, erro: "pedido inválido" };
  try {
    return { ok: true, dados: await gh.corrigir(repo, id) };
  } catch (e) {
    return { ok: false, erro: (e as Error).message };
  }
}

export async function conectarVercel(token: string): Promise<{ ok: true; conta: string } | { ok: false; erro: string }> {
  const t = token.trim();
  if (!/^[A-Za-z0-9_-]{16,200}$/.test(t)) return { ok: false, erro: "isso não parece um token da Vercel" };
  try {
    return { ok: true, conta: (await gh.conectarVercel(t)).conta };
  } catch (e) {
    return { ok: false, erro: (e as Error).message };
  }
}

export async function corrigirTudo(repo: string) {
  if (!nome.test(repo)) return { ok: false as const, erro: "pedido inválido" };
  try {
    return { ok: true as const, itens: (await gh.corrigirTudo(repo)).itens };
  } catch (e) {
    return { ok: false as const, erro: (e as Error).message };
  }
}
