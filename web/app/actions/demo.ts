"use server";

import { revalidatePath } from "next/cache";
import {
  ApiError,
  advanceDemoNotification,
  clearDemoAlerts,
  createDemoAlert,
  resolveDemoAlerts,
  type NewDemoAlert,
} from "@/lib/api";
import type { DemoAlertResult } from "@/lib/demo";
import type { NotificationLog } from "@/lib/types";

export type DemoActionResult<T> = { ok: true; data: T } | { ok: false; error: string };

// Same contract as app/actions/data.ts: ApiErrors become a message for the
// UI, anything else (session redirects, network failures) is rethrown.
async function run<T>(call: () => Promise<T>, revalidate: boolean): Promise<DemoActionResult<T>> {
  try {
    const data = await call();
    if (revalidate) revalidatePath("/", "layout");
    return { ok: true, data };
  } catch (err) {
    if (err instanceof ApiError) return { ok: false, error: err.message };
    throw err;
  }
}

export async function generateDemoAlertAction(
  values: NewDemoAlert
): Promise<DemoActionResult<DemoAlertResult>> {
  return run(() => createDemoAlert(values), true);
}

// No revalidation: it fires on a timer to animate the ticks, and the other
// screen polls anyway.
export async function advanceDemoNotificationAction(
  id: string
): Promise<DemoActionResult<NotificationLog>> {
  return run(() => advanceDemoNotification(id), false);
}

export async function resolveDemoAlertsAction(): Promise<DemoActionResult<{ resolved: number }>> {
  return run(() => resolveDemoAlerts(), true);
}

export async function clearDemoAlertsAction(): Promise<DemoActionResult<{ deleted: number }>> {
  return run(() => clearDemoAlerts(), true);
}
