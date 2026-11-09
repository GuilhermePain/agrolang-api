# Gerador de alertas para o dia do pitch — Design

Data: 2026-11-09 · Status: aprovado em conversa (seções 1 a 3)

## 1. Objetivo

No dia da apresentação não queremos depender de alertas reais vindos das APIs de clima. Esta entrega adiciona uma página **`/demo`** onde o apresentador gera alertas sob demanda e os professores veem, no app, exatamente o que o produtor veria em cada tipo de alerta:

- alerta **in-app** (semáforo do dashboard, lista de alertas, página da propriedade);
- **mensagem de WhatsApp** (log em `/notifications` + mockup de conversa);
- **push PWA** (notificação no celular), quando a sessão de PWA terminar.

## 2. Decisões tomadas

| Tema | Decisão |
|---|---|
| Canais | In-app, mockup de WhatsApp e push PWA. |
| Realismo | O alerta é gravado nas mesmas tabelas do fluxo real, para o app reagir como em produção. Nada é enviado de verdade ao WhatsApp. |
| Proteção | **Só login.** Qualquer usuário logado acessa `/demo`, mas tudo é escopado às propriedades do próprio usuário. Rota oculta, sem link no menu. |
| Setup do dia | Duas telas: notebook com o gerador e celular (ou outra aba) com o app do produtor. O app precisa atualizar sozinho (polling). |
| Arquitetura | Endpoints novos na API Go (`/demo/...`) + página Next. Escolhida em vez de mock só no front (não reflete o app) e de forçar o `/scan/run` (mexe no scan global, com achados de segurança em aberto). |
| Fases | Fase 1 independe do PWA. Fase 2 troca o `PushSender` noop pelo push real. |

## 3. Arquitetura

```
/demo (Next, logado) ──server action──► POST /demo/alerts (Go, RequireSession)
                                           │ valida: propriedade é do usuário
                                           ├─► INSERT alerts (is_demo = true)
                                           ├─► INSERT notification_logs (BuildMessage real, status sent)
                                           └─► PushSender.Send(...)   ← noop na fase 1
Celular / outra aba: dashboard e /notifications fazem polling (~5 s)
```

### 3.1 Banco

Migration `000006_add_alerts_is_demo`: `ALTER TABLE alerts ADD COLUMN is_demo BOOLEAN NOT NULL DEFAULT false`. O `down` remove a coluna. Se a sessão de PWA criar outra migration, renumeramos no merge.

`notification_logs` não muda. Logs de demo são identificados pelo `alert_id` que aponta para um alerta com `is_demo = true`.

### 3.2 API

Todas atrás de `RequireSession`, com SQL escopado ao dono (`JOIN properties/producers ... user_id`).

| Rota | Corpo | Efeito |
|---|---|---|
| `POST /demo/alerts` | `property_id`, `alert_type`, `level`, `channels` (`in_app`, `whatsapp`, `push`) | Cria o alerta e, conforme `channels`, o log de WhatsApp e o push. Período: hoje até hoje + 2 dias. Devolve alerta, log, mensagem e estado do push. |
| `POST /demo/notifications/{id}/advance` | — | Avança o log de demo: `sent` → `delivered` → `read`, preenchendo `delivered_at` / `read_at`. |
| `POST /demo/resolve` | — | Resolve (`resolved_at = now()`) todos os alertas `is_demo` abertos do usuário. Usado pelo preset "Voltar ao normal". |
| `DELETE /demo/alerts` | — | Apaga os alertas `is_demo` do usuário e os logs de WhatsApp ligados a eles. |

Validações: `alert_type` ∈ {`severe_water_stress`, `frost`, `heat_wave`, `heavy_rain`} e `level` ∈ {`medium`, `critical`}, contra o enum do pacote `risk`. A mensagem usa o `notifier.BuildMessage` real.

`PushSender` é uma interface (`Send(ctx, userID, title, body) error`) com implementação noop na fase 1.

### 3.3 Interação com o scan real

- `ResolveInactiveForProperty` passa a **ignorar** alertas `is_demo`; senão o próximo ciclo do scan resolveria o alerta de demo no meio da apresentação.
- `HasActiveAlert` não muda. Um alerta de demo do mesmo tipo pode suprimir um alerta real, aceitável numa demo.
- Alertas de demo têm aparência normal no app, sem selo, para a apresentação parecer real.

### 3.4 Web

Página `/demo`, no mesmo estilo visual do app (bordas grossas, fonte mono, tokens existentes):

1. **Propriedade alvo:** select com as propriedades do usuário, mostrando cultura e risco atual.
2. **Presets de um clique:** Geada (crítico), Onda de calor (crítico), Estresse hídrico severo (crítico), Chuva forte (médio) e "Voltar ao normal" (chama /demo/resolve).
3. **Modo personalizado** (recolhido): tipo e nível livres.
4. **Canais:** toggles In-app e WhatsApp (ligados por padrão). Push desabilitado com a etiqueta "aguardando PWA" até a fase 2.
5. **Painel de resultado:** mockup de conversa de WhatsApp com a mensagem real; ticks evoluem enviado → entregue → lido (a página chama `advance` em ~2 s e ~5 s). Lista dos alertas gerados e botão "Limpar alertas de demo".

Polling (~5 s) no dashboard e em `/notifications` para a segunda tela atualizar sozinha. A lógica pura (presets, mapeamento de ticks) fica em `web/lib/` com testes unitários.

## 4. Erros

- Propriedade alheia ou inexistente: 404.
- Tipo ou nível inválido: 400.
- Produtor sem telefone: o alerta in-app é criado, o log de WhatsApp é pulado e a UI avisa.
- Falha no push: não derruba a requisição; retorna `push: "failed"` e a UI mostra aviso.

## 5. Testes

- Repository: criar com `is_demo`, escopo por dono, limpar só os de demo, scan não resolve alerta de demo.
- Handler: 401 sem sessão, 404 em propriedade alheia, 400 em enum inválido, caminho feliz com e sem telefone, `advance` na ordem correta.
- Web: testes unitários da lógica pura.
- `go test` zera as tabelas do banco de dev. Testes de repository rodam em um Postgres separado, não no `agrolang-db-1` com os dados de desenvolvimento.

## 6. Riscos e fora de escopo

- **Exposição em produção:** com "só login", `/demo` fica acessível a qualquer usuário logado. Mitigação: tudo escopado ao dono. Se necessário, uma flag `DEMO_MODE` que devolve 404 é uma mudança pequena.
- Não toca em `proxy.ts`, `layout.tsx`, `next.config.ts` nem `sw.js` (em edição na sessão de PWA). `/demo` só exige login; confirmar na implementação que o `proxy.ts` atual não bloqueia a rota.
- Fora de escopo: envio real de WhatsApp, o push em si (fase 2), correção dos achados de segurança em aberto (`/scan/run`, webhook, rate limit).
