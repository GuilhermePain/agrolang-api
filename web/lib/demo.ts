import type { Alert, NotificationLog, RiskLevel } from "./types";

export type DemoAlertType = "severe_water_stress" | "frost" | "heat_wave" | "heavy_rain";
export type DemoLevel = Exclude<RiskLevel, "low">;
export type DemoChannel = "in_app" | "whatsapp" | "push";

export type DemoPreset = {
  id: string;
  label: string;
  alertType: DemoAlertType;
  level: DemoLevel;
};

export const DEMO_ALERT_TYPES: { value: DemoAlertType; label: string }[] = [
  { value: "frost", label: "Geada" },
  { value: "heat_wave", label: "Onda de calor" },
  { value: "severe_water_stress", label: "Estresse hídrico severo" },
  { value: "heavy_rain", label: "Chuva forte" },
];

export const DEMO_LEVELS: { value: DemoLevel; label: string }[] = [
  { value: "critical", label: "Crítico" },
  { value: "medium", label: "Médio" },
];

export const DEMO_PRESETS: DemoPreset[] = [
  { id: "frost-critical", label: "Geada", alertType: "frost", level: "critical" },
  { id: "heat-critical", label: "Onda de calor", alertType: "heat_wave", level: "critical" },
  {
    id: "water-critical",
    label: "Estresse hídrico severo",
    alertType: "severe_water_stress",
    level: "critical",
  },
  { id: "rain-medium", label: "Chuva forte", alertType: "heavy_rain", level: "medium" },
];

/** Delay (ms) after generating before the page advances the WhatsApp ticks. */
export const DEMO_TICK_DELAYS_MS = { delivered: 2000, read: 5000 } as const;

export type DemoAlertResult = {
  alert: Alert;
  notification: NotificationLog | null;
  message: string;
  whatsapp: "off" | "sent" | "skipped_no_phone";
  push: "off" | "sent" | "unavailable" | "failed";
};

/** WhatsApp-style ticks for a delivery status. */
export function ticksFor(status: string): { count: 1 | 2; read: boolean } {
  if (status === "delivered") return { count: 2, read: false };
  if (status === "read") return { count: 2, read: true };
  return { count: 1, read: false };
}

/** In-app is always on (the alert itself); WhatsApp is optional. Push is added in phase 2. */
export function channelsPayload(whatsapp: boolean): DemoChannel[] {
  return whatsapp ? ["in_app", "whatsapp"] : ["in_app"];
}

/** A warning to show next to the result, or null when everything went as asked. */
export function whatsappNotice(result: DemoAlertResult): string | null {
  if (result.whatsapp === "skipped_no_phone") {
    return "O produtor desta propriedade não tem telefone cadastrado: o alerta in-app foi criado, mas nenhuma mensagem de WhatsApp foi registrada.";
  }
  return null;
}
