import { ticksFor } from "@/lib/demo";

type WhatsAppMockProps = {
  producerName: string;
  phone: string;
  message: string;
  sentAt: string;
  status: string;
};

export default function WhatsAppMock({ producerName, phone, message, sentAt, status }: WhatsAppMockProps) {
  const ticks = ticksFor(status);
  return (
    <div className="w-full max-w-sm overflow-hidden border-2 border-ink bg-[#efeae2] shadow-[var(--shadow-hard)]">
      <div className="flex items-center gap-3 bg-[#075e54] px-3 py-2 text-white">
        <span className="flex h-8 w-8 items-center justify-center rounded-full bg-white/20 font-mono text-xs font-bold">
          {producerName.slice(0, 1).toUpperCase()}
        </span>
        <div className="min-w-0">
          <p className="truncate text-sm font-semibold">AgroResiliente &rarr; {producerName}</p>
          <p className="truncate font-mono text-[10px] opacity-80">{phone}</p>
        </div>
      </div>

      <div className="p-3">
        <div className="ml-auto max-w-[90%] rounded-lg rounded-tr-none bg-[#d9fdd3] px-3 py-2 text-sm text-black shadow-sm">
          <p className="whitespace-pre-line">{message}</p>
          <p className="mt-1 flex items-center justify-end gap-1 font-mono text-[10px] text-black/50">
            <span>{new Date(sentAt).toLocaleTimeString("pt-BR", { hour: "2-digit", minute: "2-digit" })}</span>
            <span
              aria-label={ticks.read ? "Lida" : ticks.count === 2 ? "Entregue" : "Enviada"}
              className={`text-xs font-bold leading-none ${ticks.read ? "text-sky-500" : "text-black/40"}`}
            >
              {ticks.count === 2 ? "✓✓" : "✓"}
            </span>
          </p>
        </div>
      </div>
    </div>
  );
}
