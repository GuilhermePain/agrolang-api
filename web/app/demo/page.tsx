import Link from "next/link";
import { unstable_rethrow } from "next/navigation";
import { getPropertyAlerts, listProducers, listProperties, type Producer, type Property } from "@/lib/api";
import { cropLabels, currentRiskLevel } from "@/lib/risk";
import { requireUser } from "@/lib/session";
import DemoPanel, { type DemoPropertyOption } from "@/components/demo/DemoPanel";

export const metadata = { title: "Gerador de alertas (demo)" };

export default async function DemoPage() {
  await requireUser();

  let options: DemoPropertyOption[] = [];
  let error: string | null = null;

  try {
    const [properties, producers] = await Promise.all([listProperties(), listProducers()]);
    const producerById = new Map<string, Producer>(producers.map((p) => [p.id, p]));
    options = await Promise.all(
      properties.map(async (property: Property) => {
        const producer = producerById.get(property.producer_id);
        const alerts = await getPropertyAlerts(property.id);
        const crop = cropLabels[property.crop.toLowerCase()] || property.crop;
        return {
          id: property.id,
          label: `${crop} · ${producer?.name ?? "Produtor"}`,
          producerName: producer?.name ?? "Produtor",
          risk: currentRiskLevel(alerts),
        };
      })
    );
  } catch (err) {
    unstable_rethrow(err);
    error = "Não foi possível carregar as propriedades. Verifique se a API está em execução.";
  }

  return (
    <div className="flex min-h-0 flex-1 flex-col overflow-y-auto">
      <div className="mx-auto flex w-full max-w-6xl flex-col gap-6 p-5 sm:p-8">
        <header className="border-b-2 border-ink pb-5">
          <Link
            href="/"
            className="inline-flex items-center gap-1.5 font-mono text-xs font-semibold uppercase tracking-wide text-accent"
          >
            &larr; Voltar ao mapa de risco
          </Link>
          <p className="mt-2 font-mono text-[11px] uppercase tracking-[0.25em] text-ink-soft">
            Apresentação &middot; alertas de demonstração
          </p>
          <h1 className="font-display text-3xl italic text-ink">Gerador de alertas</h1>
          <p className="mt-1 max-w-2xl text-sm text-ink-soft">
            Cria alertas no mesmo formato dos reais para mostrar como o produtor os recebe. O push chega de verdade
            nos celulares com notificações ativadas nesta conta; o WhatsApp é só simulado. Abra o painel do produtor
            em outra tela: ele atualiza sozinho a cada poucos segundos.
          </p>
        </header>

        {error && (
          <p className="border-2 border-risk-critical bg-risk-critical-bg px-4 py-3 font-mono text-sm text-risk-critical">
            {error}
          </p>
        )}

        {!error && options.length === 0 ? (
          <div className="border-2 border-dashed border-line p-10 text-center font-mono text-sm text-ink-soft">
            Cadastre ao menos uma propriedade para gerar alertas de demonstração.
            <div className="mt-3">
              <Link
                href="/properties/new"
                className="inline-flex min-h-11 items-center border border-ink bg-accent px-3 font-mono text-[11px] font-semibold uppercase tracking-wide text-paper"
              >
                + Talhão
              </Link>
            </div>
          </div>
        ) : (
          !error && <DemoPanel properties={options} />
        )}
      </div>
    </div>
  );
}
