"use client";

import { useEffect, useRef, useState } from "react";
import {
  advanceDemoNotificationAction,
  clearDemoAlertsAction,
  generateDemoAlertAction,
  resolveDemoAlertsAction,
} from "@/app/actions/demo";
import {
  DEMO_ALERT_TYPES,
  DEMO_LEVELS,
  DEMO_PRESETS,
  DEMO_TICK_DELAYS_MS,
  channelsPayload,
  whatsappNotice,
  type DemoAlertResult,
  type DemoAlertType,
  type DemoLevel,
} from "@/lib/demo";
import { riskLabels } from "@/lib/risk";
import type { RiskLevel } from "@/lib/types";
import WhatsAppMock from "./WhatsAppMock";

export type DemoPropertyOption = {
  id: string;
  label: string;
  producerName: string;
  risk: RiskLevel;
};

type Run = {
  key: string;
  propertyLabel: string;
  producerName: string;
  result: DemoAlertResult;
  status: string;
};

// Shown when a server action throws (API down, network failure) instead of returning { ok: false }.
const CONNECTION_ERROR = "Falha de conexão com o servidor. Confira se a API está no ar e tente de novo.";

const typeLabel =(v: string) => DEMO_ALERT_TYPES.find((t) => t.value === v)?.label ?? v;

const btn =
  "border-2 border-ink bg-card px-3 py-2 font-mono text-xs font-semibold uppercase tracking-wide text-ink shadow-[2px_2px_0px_0px_rgba(0,0,0,1)] transition hover:bg-ink hover:text-paper active:translate-x-0.5 active:translate-y-0.5 disabled:opacity-50";

export default function DemoPanel({ properties }: { properties: DemoPropertyOption[] }) {
  const [propertyId, setPropertyId] = useState(properties[0]?.id ?? "");
  const [whatsapp, setWhatsapp] = useState(true);
  const [customOpen, setCustomOpen] = useState(false);
  const [customType, setCustomType] = useState<DemoAlertType>("frost");
  const [customLevel, setCustomLevel] = useState<DemoLevel>("critical");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [info, setInfo] = useState<string | null>(null);
  const [runs, setRuns] = useState<Run[]>([]);
  const timers = useRef<ReturnType<typeof setTimeout>[]>([]);

  useEffect(() => {
    const pending = timers.current;
    return () => pending.forEach(clearTimeout);
  }, []);

  const selected = properties.find((p) => p.id === propertyId);

  function setRunStatus(key: string, status: string) {
    setRuns((prev) => prev.map((r) => (r.key === key ? { ...r, status } : r)));
  }

  function scheduleTicks(key: string, notificationId: string) {
    const step = (delay: number) =>
      setTimeout(async () => {
        try {
          const res = await advanceDemoNotificationAction(notificationId);
          if (res.ok) setRunStatus(key, res.data.status);
        } catch {
          // Cosmetic tick animation: a failed call just leaves the ticks as they are.
        }
      }, delay);
    timers.current.push(
      step(DEMO_TICK_DELAYS_MS.delivered),
      step(DEMO_TICK_DELAYS_MS.read)
    );
  }

  async function generate(alertType: DemoAlertType, level: DemoLevel) {
    if (!selected) return;
    setBusy(true);
    setError(null);
    setInfo(null);
    try {
      const res = await generateDemoAlertAction({
        property_id: selected.id,
        alert_type: alertType,
        level,
        channels: channelsPayload(whatsapp),
      });
      if (!res.ok) {
        setError(res.error);
        return;
      }
      const key = res.data.alert.id;
      setRuns((prev) => [
        {
          key,
          propertyLabel: selected.label,
          producerName: selected.producerName,
          result: res.data,
          status: res.data.notification?.status ?? "sent",
        },
        ...prev,
      ]);
      setInfo(whatsappNotice(res.data));
      if (res.data.notification) scheduleTicks(key, res.data.notification.id);
    } catch {
      setError(CONNECTION_ERROR);
    } finally {
      setBusy(false);
    }
  }

  async function backToNormal() {
    setBusy(true);
    setError(null);
    setInfo(null);
    try {
      const res = await resolveDemoAlertsAction();
      if (!res.ok) setError(res.error);
      else setInfo(`${res.data.resolved} alerta(s) de demonstração resolvido(s).`);
    } catch {
      setError(CONNECTION_ERROR);
    } finally {
      setBusy(false);
    }
  }

  async function clearAll() {
    setBusy(true);
    setError(null);
    setInfo(null);
    try {
      const res = await clearDemoAlertsAction();
      if (!res.ok) {
        setError(res.error);
        return;
      }
      timers.current.forEach(clearTimeout);
      timers.current.length = 0;
      setRuns([]);
      setInfo(`${res.data.deleted} alerta(s) de demonstração apagado(s).`);
    } catch {
      setError(CONNECTION_ERROR);
    } finally {
      setBusy(false);
    }
  }

  return (
    <div className="grid gap-6 lg:grid-cols-[minmax(0,26rem)_1fr]">
      <section className="flex flex-col gap-5">
        <div>
          <label htmlFor="demo-property" className="font-mono text-[11px] font-semibold uppercase tracking-wide text-ink-soft">
            Propriedade alvo
          </label>
          <select
            id="demo-property"
            value={propertyId}
            onChange={(e) => setPropertyId(e.target.value)}
            className="mt-1 min-h-11 w-full border-2 border-ink bg-card px-3 font-mono text-sm text-ink"
          >
            {properties.map((p) => (
              <option key={p.id} value={p.id}>
                {p.label} · risco {riskLabels[p.risk].toLowerCase()}
              </option>
            ))}
          </select>
        </div>

        <fieldset className="flex flex-col gap-2">
          <legend className="font-mono text-[11px] font-semibold uppercase tracking-wide text-ink-soft">
            Canais
          </legend>
          <label className="flex min-h-11 items-center gap-2 font-mono text-sm text-ink">
            <input type="checkbox" checked readOnly disabled className="h-4 w-4" />
            No aplicativo (sempre)
          </label>
          <label className="flex min-h-11 items-center gap-2 font-mono text-sm text-ink">
            <input
              type="checkbox"
              checked={whatsapp}
              onChange={(e) => setWhatsapp(e.target.checked)}
              className="h-4 w-4"
            />
            WhatsApp (log + mockup)
          </label>
          <label className="flex min-h-11 items-center gap-2 font-mono text-sm text-ink-soft">
            <input type="checkbox" disabled className="h-4 w-4" />
            Push no celular
            <span className="border border-line px-1.5 py-0.5 text-[10px] uppercase">aguardando PWA</span>
          </label>
        </fieldset>

        <div>
          <p className="font-mono text-[11px] font-semibold uppercase tracking-wide text-ink-soft">
            Gerar alerta
          </p>
          <div className="mt-2 grid grid-cols-1 gap-2 sm:grid-cols-2">
            {DEMO_PRESETS.map((preset) => (
              <button
                key={preset.id}
                type="button"
                disabled={busy || !selected}
                onClick={() => generate(preset.alertType, preset.level)}
                className={`${btn} text-left ${preset.level === "critical" ? "border-risk-critical text-risk-critical" : "border-risk-medium text-risk-medium"}`}
              >
                {preset.label}
                <span className="block text-[10px] font-normal opacity-80">{riskLabels[preset.level]}</span>
              </button>
            ))}
          </div>
        </div>

        <div className="flex flex-wrap gap-2">
          <button type="button" disabled={busy} onClick={backToNormal} className={btn}>
            Voltar ao normal
          </button>
          <button type="button" disabled={busy} onClick={clearAll} className={btn}>
            Limpar alertas de demo
          </button>
        </div>

        <details open={customOpen} onToggle={(e) => setCustomOpen(e.currentTarget.open)} className="border-2 border-dashed border-line p-3">
          <summary className="cursor-pointer font-mono text-xs font-semibold uppercase tracking-wide text-ink">
            Modo personalizado
          </summary>
          <div className="mt-3 flex flex-col gap-3">
            <select
              aria-label="Tipo de alerta"
              value={customType}
              onChange={(e) => setCustomType(e.target.value as DemoAlertType)}
              className="min-h-11 border-2 border-ink bg-card px-3 font-mono text-sm"
            >
              {DEMO_ALERT_TYPES.map((t) => (
                <option key={t.value} value={t.value}>
                  {t.label}
                </option>
              ))}
            </select>
            <select
              aria-label="Nível"
              value={customLevel}
              onChange={(e) => setCustomLevel(e.target.value as DemoLevel)}
              className="min-h-11 border-2 border-ink bg-card px-3 font-mono text-sm"
            >
              {DEMO_LEVELS.map((l) => (
                <option key={l.value} value={l.value}>
                  {l.label}
                </option>
              ))}
            </select>
            <button
              type="button"
              disabled={busy || !selected}
              onClick={() => generate(customType, customLevel)}
              className={btn}
            >
              Gerar
            </button>
          </div>
        </details>

        {error && (
          <p role="alert" className="border-2 border-risk-critical bg-risk-critical-bg px-3 py-2 font-mono text-xs text-risk-critical">
            {error}
          </p>
        )}
        {info && (
          <p role="status" className="border-2 border-risk-medium bg-risk-medium-bg px-3 py-2 font-mono text-xs text-ink">
            {info}
          </p>
        )}
      </section>

      <section aria-label="Alertas gerados" className="flex flex-col gap-4">
        {runs.length === 0 ? (
          <p className="border-2 border-dashed border-line px-4 py-6 font-mono text-sm text-ink-soft">
            Nenhum alerta gerado nesta sessão. Escolha uma propriedade e clique em um tipo de alerta.
          </p>
        ) : (
          runs.map((run) => (
            <article key={run.key} className="flex flex-col gap-3 border-2 border-ink bg-card p-4 shadow-[var(--shadow-hard)]">
              <header className="flex flex-wrap items-center justify-between gap-2">
                <div>
                  <h3 className="font-display text-base font-semibold text-ink">
                    {typeLabel(run.result.alert.alert_type)}
                  </h3>
                  <p className="font-mono text-[11px] text-ink-soft">{run.propertyLabel}</p>
                </div>
                <span className="border-2 border-ink px-2 py-0.5 font-mono text-[10px] font-bold uppercase">
                  {riskLabels[run.result.alert.level]}
                </span>
              </header>
              <p className="font-mono text-[11px] text-ink-soft">
                No app: criado · WhatsApp: {run.result.whatsapp === "sent" ? "registrado" : run.result.whatsapp === "off" ? "desligado" : "sem telefone"} ·
                Push: {run.result.push === "off" ? "desligado" : run.result.push === "unavailable" ? "indisponível" : run.result.push === "sent" ? "enviado" : "falhou"}
              </p>
              {run.result.notification && (
                <WhatsAppMock
                  producerName={run.producerName}
                  phone={run.result.notification.phone}
                  message={run.result.message}
                  sentAt={run.result.notification.sent_at}
                  status={run.status}
                />
              )}
            </article>
          ))
        )}
      </section>
    </div>
  );
}
