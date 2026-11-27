import { describe, expect, it } from "vitest";
import { pushSupport, sameKey, urlBase64ToBytes } from "./push";

const env = { hasApis: true, isIos: false, standalone: false, permission: "default" };

describe("pushSupport", () => {
  it("supports a capable browser", () => {
    expect(pushSupport(env)).toBe("supported");
  });
  it("asks iOS Safari users to install first", () => {
    expect(pushSupport({ ...env, isIos: true, hasApis: false })).toBe("ios-needs-install");
  });
  it("supports an installed iOS app", () => {
    expect(pushSupport({ ...env, isIos: true, standalone: true })).toBe("supported");
  });
  it("reports missing APIs", () => {
    expect(pushSupport({ ...env, hasApis: false })).toBe("unsupported");
  });
  it("reports a blocked permission", () => {
    expect(pushSupport({ ...env, permission: "denied" })).toBe("denied");
  });
});

describe("urlBase64ToBytes", () => {
  it("decodes base64url without padding", () => {
    expect(Array.from(urlBase64ToBytes("-_8"))).toEqual([251, 255]);
  });
});

describe("sameKey", () => {
  it("compares the subscription key with the server key", () => {
    const key = urlBase64ToBytes("-_8");
    expect(sameKey(key.buffer, key)).toBe(true);
    expect(sameKey(urlBase64ToBytes("AAA").buffer, key)).toBe(false);
    expect(sameKey(null, key)).toBe(false);
  });
});
