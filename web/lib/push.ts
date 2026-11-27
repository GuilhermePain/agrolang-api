// Pure Web Push helpers; the browser side lives in components/PushToggle.tsx.

/** What PushSubscription.toJSON() yields and the API accepts. */
export type PushSubscriptionPayload = {
  endpoint: string;
  keys: { p256dh: string; auth: string };
};

export type PushSupport = "supported" | "ios-needs-install" | "unsupported" | "denied";

export type PushEnvironment = {
  hasApis: boolean;
  isIos: boolean;
  standalone: boolean;
  permission: string;
};

/** iOS only exposes push to apps installed on the home screen (16.4+). */
export function pushSupport(env: PushEnvironment): PushSupport {
  if (env.isIos && !env.standalone) return "ios-needs-install";
  if (!env.hasApis) return "unsupported";
  if (env.permission === "denied") return "denied";
  return "supported";
}

/** VAPID keys travel as base64url; subscribe() wants raw bytes. */
export function urlBase64ToBytes(value: string): Uint8Array<ArrayBuffer> {
  const padded = value.padEnd(Math.ceil(value.length / 4) * 4, "=");
  const binary = atob(padded.replace(/-/g, "+").replace(/_/g, "/"));
  const bytes = new Uint8Array(binary.length);
  for (let i = 0; i < binary.length; i++) bytes[i] = binary.charCodeAt(i);
  return bytes;
}

export function sameKey(current: ArrayBuffer | null, expected: Uint8Array): boolean {
  if (!current) return false;
  const bytes = new Uint8Array(current);
  return bytes.length === expected.length && bytes.every((b, i) => b === expected[i]);
}
