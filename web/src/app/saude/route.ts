// Healthcheck do contêiner: responde sem depender da API do eqa.
export const dynamic = "force-dynamic";
export function GET() {
  return new Response("ok");
}
