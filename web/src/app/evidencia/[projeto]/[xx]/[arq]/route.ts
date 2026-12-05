// Repassa a evidência da API do eqa, acrescentando o token no servidor.
import { api } from "@/lib/api";

export async function GET(_: Request, ctx: { params: Promise<{ projeto: string; xx: string; arq: string }> }) {
  const { projeto, xx, arq } = await ctx.params;
  if (!/^[0-9a-f]{2}$/.test(xx) || !/^[0-9a-f]{64}(\.[a-z0-9]{1,10})?$/.test(arq)) {
    return new Response("evidência inválida", { status: 400 });
  }
  const r = await api.evidencia(decodeURIComponent(projeto), xx, arq);
  if (!r.ok || !r.body) return new Response("não encontrada", { status: r.status });
  return new Response(r.body, {
    headers: {
      "Content-Type": r.headers.get("Content-Type") ?? "application/octet-stream",
      "Content-Security-Policy": "default-src 'none'; img-src 'self'; style-src 'unsafe-inline'; sandbox",
      "Cache-Control": "private, max-age=31536000, immutable",
    },
  });
}
