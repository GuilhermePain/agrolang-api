"use server";

import { ApiError, getPushPublicKey, savePushSubscription } from "@/lib/api";
import type { PushSubscriptionPayload } from "@/lib/push";

/** The VAPID public key, or null when the server has push disabled or fails. */
export async function getPushKeyAction(): Promise<string | null> {
  try {
    return (await getPushPublicKey()).public_key;
  } catch (err) {
    if (err instanceof ApiError) return null;
    throw err;
  }
}

export async function savePushSubscriptionAction(subscription: PushSubscriptionPayload): Promise<boolean> {
  try {
    await savePushSubscription(subscription);
    return true;
  } catch (err) {
    if (err instanceof ApiError) return false;
    throw err;
  }
}
