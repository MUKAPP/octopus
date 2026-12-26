import { useEffect, useRef, useState } from 'react';
import { useLocale } from 'use-intl';
import { invokeExtensionAction, type UIManifestItem } from '@/api/extensions';
import { toast } from '@/components/common/Toast';
import { useNavStore } from '@/components/modules/navbar';
import { resolveAppURL } from '@/lib/base-url';

const IFRAME_CSP_META =
    `<meta http-equiv="Content-Security-Policy" content="default-src 'none'; script-src 'unsafe-inline'; style-src 'unsafe-inline'; img-src data:; connect-src 'none'; form-action 'none'; base-uri 'none'">`;

interface RpcRequestEnvelope {
    type: 'octopus.ext.rpc';
    id: string | number;
    op: string;
    payload?: Record<string, unknown>;
}

function isRpcEnvelope(raw: unknown): raw is RpcRequestEnvelope {
    if (!raw || typeof raw !== 'object') return false;
    const rec = raw as Record<string, unknown>;
    return (
        rec.type === 'octopus.ext.rpc' &&
        (typeof rec.id === 'string' || typeof rec.id === 'number') &&
        typeof rec.op === 'string'
    );
}

function injectCSPMeta(html: string): string {
    const headMatch = /<head[^>]*>/i.exec(html);
    if (headMatch && headMatch.index !== undefined) {
        const insertAt = headMatch.index + headMatch[0].length;
        return html.slice(0, insertAt) + IFRAME_CSP_META + html.slice(insertAt);
    }
    return `<!doctype html><html><head>${IFRAME_CSP_META}</head><body>${html}</body></html>`;
}

/**
 * 隔离扩展页面容器：由宿主拉取摘要锁定的 HTML 并通过 srcDoc 注入无同源权限的沙箱 iframe，
 * 避免向第三方代码共享管理端 Cookie、Origin 或 DOM。
 */
export function IsolatedExtensionFrame({ item }: { item: UIManifestItem }) {
    const locale = useLocale();
    const iframeRef = useRef<HTMLIFrameElement | null>(null);
    const [state, setState] = useState<{ url: string; html: string | null; error: string | null }>({
        url: '',
        html: null,
        error: null,
    });

    const entryURL = item.client_entry_url ?? '';

    useEffect(() => {
        if (!entryURL) return;
        let cancelled = false;
        const controller = new AbortController();

        fetch(resolveAppURL(entryURL), {
            credentials: 'same-origin',
            signal: controller.signal,
        })
            .then(async (res) => {
                if (!res.ok) {
                    throw new Error(`HTTP ${res.status}`);
                }
                const text = await res.text();
                if (!cancelled) {
                    setState({ url: entryURL, html: injectCSPMeta(text), error: null });
                }
            })
            .catch((err: unknown) => {
                if (cancelled || controller.signal.aborted) return;
                const message = err instanceof Error ? err.message : String(err);
                setState({ url: entryURL, html: null, error: message });
            });

        return () => {
            cancelled = true;
            controller.abort();
        };
    }, [entryURL]);

    useEffect(() => {
        const onMessage = (event: MessageEvent) => {
            const win = iframeRef.current?.contentWindow;
            if (!win || event.source !== win) return;
            if (!isRpcEnvelope(event.data)) return;

            const { id, op, payload } = event.data;
            const reply = (ok: boolean, body: { data?: unknown; error?: string }) => {
                win.postMessage(
                    {
                        type: 'octopus.ext.rpc.result',
                        id,
                        ok,
                        ...(ok ? { data: body.data } : { error: body.error }),
                    },
                    '*',
                );
            };

            const caps = new Set(item.capabilities ?? []);
            switch (op) {
                case 'meta.get':
                    reply(true, {
                        data: {
                            extensionId: item.id,
                            name: item.name,
                            version: item.version,
                            locale,
                            config: item.config ?? {},
                        },
                    });
                    return;
                case 'toast.show': {
                    if (!caps.has('toast') && !caps.has('ui')) {
                        reply(false, { error: 'capability_denied:toast' });
                        return;
                    }
                    const rawMsg = typeof payload?.message === 'string' ? payload.message.slice(0, 256) : '';
                    const level = typeof payload?.level === 'string' ? payload.level : 'info';
                    if (level === 'success') toast.success(rawMsg);
                    else if (level === 'error') toast.error(rawMsg);
                    else toast.info(rawMsg);
                    reply(true, { data: { shown: true } });
                    return;
                }
                case 'navigate': {
                    if (!caps.has('navigate')) {
                        reply(false, { error: 'capability_denied:navigate' });
                        return;
                    }
                    const routeId = typeof payload?.routeId === 'string' ? payload.routeId.trim() : '';
                    if (!routeId) {
                        reply(false, { error: 'invalid_route_id' });
                        return;
                    }
                    useNavStore.getState().setActiveItem(routeId);
                    reply(true, { data: { routeId } });
                    return;
                }
                case 'action.invoke': {
                    if (!caps.has('actions')) {
                        reply(false, { error: 'capability_denied:actions' });
                        return;
                    }
                    const actionName = typeof payload?.action === 'string' ? payload.action.trim() : '';
                    const actionPayload =
                        payload?.payload && typeof payload.payload === 'object' && !Array.isArray(payload.payload)
                            ? (payload.payload as Record<string, unknown>)
                            : {};
                    if (!actionName) {
                        reply(false, { error: 'invalid_action' });
                        return;
                    }
                    invokeExtensionAction(item.id, actionName, actionPayload)
                        .then((data) => reply(true, { data }))
                        .catch((err: unknown) =>
                            reply(false, { error: err instanceof Error ? err.message : String(err) }),
                        );
                    return;
                }
                default:
                    reply(false, { error: `unsupported_op:${op}` });
            }
        };

        window.addEventListener('message', onMessage);
        return () => window.removeEventListener('message', onMessage);
    }, [item, locale]);

    if (!entryURL) {
        return (
            <div className="rounded-3xl border border-destructive/40 bg-destructive/10 p-6 text-sm text-destructive">
                Missing isolated UI entry URL for {item.id}.
            </div>
        );
    }

    if (state.url === entryURL && state.error) {
        return (
            <div className="rounded-3xl border border-destructive/40 bg-destructive/10 p-6 text-sm text-destructive">
                {item.id}@{item.version}: {state.error}
            </div>
        );
    }

    const srcDoc = state.url === entryURL ? state.html : null;
    if (!srcDoc) {
        return (
            <div className="flex h-64 items-center justify-center rounded-3xl border border-border bg-card text-sm text-muted-foreground">
                {item.name || item.id}…
            </div>
        );
    }

    return (
        <iframe
            ref={iframeRef}
            title={item.name || item.id}
            sandbox="allow-scripts"
            referrerPolicy="no-referrer"
            srcDoc={srcDoc}
            className="h-[75dvh] w-full rounded-3xl border border-border bg-card"
        />
    );
}
