import { describe, expect, it } from "vitest";
import {
  DEMO_ALERT_TYPES,
  DEMO_PRESETS,
  channelsPayload,
  resultNotice,
  ticksFor,
  whatsappNotice,
  type DemoAlertResult,
} from "./demo";

function result(over: Partial<DemoAlertResult>): DemoAlertResult {
  return {
    alert: {
      id: "a1",
      property_id: "p1",
      level: "critical",
      alert_type: "frost",
      period_start: "2026-11-09T00:00:00Z",
      period_end: "2026-11-11T00:00:00Z",
      triggered_at: "2026-11-09T12:00:00Z",
      resolved_at: null,
    },
    notification: null,
    message: "Risco de geada",
    whatsapp: "off",
    push: "off",
    ...over,
  };
}

describe("DEMO_PRESETS", () => {
  it("has unique ids and only valid alert types and levels", () => {
    const ids = DEMO_PRESETS.map((p) => p.id);
    expect(new Set(ids).size).toBe(ids.length);
    const validTypes = DEMO_ALERT_TYPES.map((t) => t.value);
    for (const preset of DEMO_PRESETS) {
      expect(validTypes).toContain(preset.alertType);
      expect(["medium", "critical"]).toContain(preset.level);
    }
  });

  it("covers the four alert types the engine can raise", () => {
    expect(new Set(DEMO_PRESETS.map((p) => p.alertType))).toEqual(
      new Set(["severe_water_stress", "frost", "heat_wave", "heavy_rain"])
    );
  });
});

describe("ticksFor", () => {
  it("shows one grey tick when sent, two grey when delivered, two blue when read", () => {
    expect(ticksFor("sent")).toEqual({ count: 1, read: false });
    expect(ticksFor("delivered")).toEqual({ count: 2, read: false });
    expect(ticksFor("read")).toEqual({ count: 2, read: true });
  });

  it("falls back to a single tick for unknown or failed statuses", () => {
    expect(ticksFor("failed")).toEqual({ count: 1, read: false });
    expect(ticksFor("whatever")).toEqual({ count: 1, read: false });
  });
});

describe("channelsPayload", () => {
  it("always includes in_app and adds the others only when asked", () => {
    expect(channelsPayload(false, false)).toEqual(["in_app"]);
    expect(channelsPayload(true, false)).toEqual(["in_app", "whatsapp"]);
    expect(channelsPayload(true, true)).toEqual(["in_app", "whatsapp", "push"]);
  });
});

describe("resultNotice", () => {
  it("tells how to enable a phone when no device is subscribed", () => {
    expect(resultNotice(result({ push: "no_devices" }))).toMatch(/Ativar notificações/);
  });

  it("joins push and whatsapp warnings", () => {
    const notice = resultNotice(result({ push: "failed", whatsapp: "skipped_no_phone" }));
    expect(notice).toMatch(/push falhou/);
    expect(notice).toMatch(/telefone/);
  });

  it("is null when everything was delivered", () => {
    expect(resultNotice(result({ push: "sent", whatsapp: "sent" }))).toBeNull();
  });
});

describe("whatsappNotice", () => {
  it("warns when the producer has no phone", () => {
    expect(whatsappNotice(result({ whatsapp: "skipped_no_phone" }))).toMatch(/telefone/i);
  });

  it("is null when nothing needs attention", () => {
    expect(whatsappNotice(result({ whatsapp: "sent" }))).toBeNull();
    expect(whatsappNotice(result({ whatsapp: "off" }))).toBeNull();
  });
});
