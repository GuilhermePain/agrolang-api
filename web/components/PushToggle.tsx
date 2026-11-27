"use client";

import { useEffect, useState } from "react";
import { getPushKeyAction, savePushSubscriptionAction } from "@/app/actions/push";
import { pushSupport, sameKey, urlBase64ToBytes, type PushSubscriptionPayload } from "@/lib/push";

type Status = "loading" | "hidden" | "off" | "on" | "denied" | "ios-needs-install" | "unsupported";

const hints: Partial<Record<Status, string>> = {
  on: "✓ Alertas ativos neste aparelho",
  denied: "Notificações bloqueadas. Libere nas configurações do navegador para este site.",
  "ios-needs-install":
    "Para receber alertas no iPhone: Compartilhar → “Adicionar à Tela de Início” e abra pelo ícone.",
  unsupported: "Este navegador não recebe notificações.",
};

function currentSupport() {
  const ios = /iPad|iPhone|iPod/.test(navigator.userAgent);
  const standalone =
    window.matchMedia("(display-mode: standalone)").matches ||
    (navigator as Navigator & { standalone?: boolean }).standalone === true;
  const hasApis = "serviceWorker" in navigator && "PushManager" in window && "Notification" in window;
  return pushSupport({
    hasApis,
    isIos: ios,
    standalone,
    permission: "Notification" in window ? Notification.permission : "default",
  });
}

async function registration(): Promise<ServiceWorkerRegistration> {
  await navigator.serviceWorker.register("/sw.js", { scope: "/", updateViaCache: "none" });
  return navigator.serviceWorker.ready;
}

// Subscribes this device (reusing a valid subscription) and stores it for the
// logged-in account.
async function subscribe(publicKey: string): Promise<boolean> {
  const worker = await registration();
  const key = urlBase64ToBytes(publicKey);
  let subscription = await worker.pushManager.getSubscription();
  if (subscription && !sameKey(subscription.options.applicationServerKey, key)) {
    await subscription.unsubscribe();
    subscription = null;
  }
  subscription ??= await worker.pushManager.subscribe({ userVisibleOnly: true, applicationServerKey: key });
  return savePushSubscriptionAction(subscription.toJSON() as PushSubscriptionPayload);
}

// Strip under the nav where a logged-in user opts this device in to alerts.
export default function PushToggle() {
  const [status, setStatus] = useState<Status>("loading");
  const [publicKey, setPublicKey] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const [failed, setFailed] = useState(false);

  useEffect(() => {
    let cancelled = false;
    const settle = (next: Status) => {
      if (!cancelled) setStatus(next);
    };

    (async () => {
      try {
        const support = currentSupport();
        if (support !== "supported") return settle(support);

        const key = await getPushKeyAction();
        if (!key) return settle("hidden");
        if (!cancelled) setPublicKey(key);

        if (Notification.permission !== "granted") return settle("off");
        const existing = await (await registration()).pushManager.getSubscription();
        // Re-saving keeps the device bound to whoever is logged in now.
        settle(existing && (await subscribe(key)) ? "on" : "off");
      } catch {
        settle("off");
      }
    })();

    return () => {
      cancelled = true;
    };
  }, []);

  async function enable() {
    if (!publicKey) return;
    setBusy(true);
    setFailed(false);
    try {
      // Must be the first await: iOS only prompts inside the tap gesture.
      const permission = await Notification.requestPermission();
      if (permission !== "granted") {
        if (permission === "denied") setStatus("denied");
        return;
      }
      if (await subscribe(publicKey)) setStatus("on");
      else setFailed(true);
    } catch {
      setFailed(true);
    } finally {
      setBusy(false);
    }
  }

  if (status === "loading" || status === "hidden") return null;

  return (
    <div className="mx-auto flex max-w-7xl flex-wrap items-center justify-end gap-2 pb-1 font-mono text-[11px] text-ink-soft">
      {status === "off" ? (
        <>
          {(failed || !publicKey) && (
            <span role="alert" className="text-risk-critical">
              Não foi possível ativar. Recarregue a página e tente de novo.
            </span>
          )}
          <button
            type="button"
            onClick={enable}
            disabled={busy || !publicKey}
            className="min-h-11 w-full border-2 border-ink bg-accent px-3 font-semibold uppercase tracking-wide text-paper disabled:opacity-50 sm:w-auto"
          >
            {busy ? "Ativando..." : "Ativar notificações neste aparelho"}
          </button>
        </>
      ) : (
        <span role="status">{hints[status]}</span>
      )}
    </div>
  );
}
