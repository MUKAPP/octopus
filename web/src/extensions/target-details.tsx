import { useState } from 'react';
import { ArrowLeft, ChevronRight, Copy } from 'lucide-react';
import { useTranslations } from 'use-intl';
import { toast } from '@/components/common/Toast';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { copyText } from '@/lib/clipboard';
import { cn } from '@/lib/utils';
import type { TargetRuntimeInfo } from './registry';
import type { TargetHit } from './target-picker';
import { RELATED_SLOTS } from './metadata';

function CopyButton({ text, label }: { text: string; label: string }) {
    const t = useTranslations('common.copy');
    return (
        <Button type="button" size="sm" variant="ghost" className="h-8 px-2 text-xs" onClick={async () => {
            try {
                await copyText(text);
                toast.success(t('success'));
            } catch {
                toast.error(t('failed'));
            }
        }}>
            <Copy className="size-3.5" />{label}
        </Button>
    );
}

function example(id: string, op: string) {
    const target = JSON.stringify(id);
    switch (op) {
        case 'add':
            if (id === 'model.row.actions') {
                return `ctx.ui.add(${target}, {
  id: ctx.extension.id + ".edit",
  component: ({ model, openEditor }) =>
    ctx.react.createElement("button", {
      type: "button", onClick: openEditor
    }, model.name)
});`;
            }
            if (id === 'log.model.before' || id === 'log.model.after') {
                return `ctx.ui.add(${target}, {
  id: ctx.extension.id + ".badge",
  component: ({ kind, state }) =>
    kind === "request"
      ? ctx.react.createElement("span", null, state)
      : null
});`;
            }
            return `ctx.ui.add(${target}, {
  id: ctx.extension.id + ".item",
  component: () => ctx.react.createElement(
    "span", null, ctx.extension.name
  )
});`;
        case 'wrap':
            return `ctx.ui.wrap(${target}, Next =>
  function Wrapped(props) {
    return ctx.react.createElement(Next, props);
  }
);`;
        case 'decorate':
            return `ctx.ui.decorate(${target}, (element, props) => element);`;
        case 'modifyProps':
            return `ctx.ui.modifyProps(${target}, props => ({ ...props }));`;
        case 'replace':
            return `const Original = ctx.ui.original(${target});
if (!Original) return;
ctx.ui.replace(${target}, props =>
  ctx.react.createElement(Original, props)
);`;
        default:
            return `ctx.ui.${op}(${target});`;
    }
}

function SDKExample({ meta }: { meta: TargetRuntimeInfo }) {
    const t = useTranslations('extensions.inspector');
    const [operation, setOperation] = useState(meta.allowedOps.includes('wrap') ? 'wrap' : meta.allowedOps[0]);
    if (!operation) return null;
    const code = example(meta.id, operation);
    return (
        <section className="space-y-2">
            <h4 className="font-medium">{t('operations')}</h4>
            <div className="flex flex-wrap gap-1">
                {meta.allowedOps.map(op => (
                    <Button key={op} type="button" variant={operation === op ? 'default' : 'outline'} size="sm"
                        className="h-7 rounded-lg px-2 font-mono text-xs" aria-pressed={operation === op} onClick={() => setOperation(op)}>
                        {op}
                    </Button>
                ))}
            </div>
            <div className="rounded-xl bg-muted/60 p-2.5">
                <div className="mb-1 flex items-center justify-between gap-1">
                    <span className="text-muted-foreground">{t('inSetup')}</span>
                    <CopyButton text={code} label={t('copyCode')} />
                </div>
                <pre className="whitespace-pre-wrap break-all text-[11px] leading-relaxed"><code>{code}</code></pre>
            </div>
            {operation === 'replace' && meta.id === 'core.layout.shell' && <p>{t('shellCapability')}</p>}
            {operation === 'replace' && meta.replacedBy && <p>{t('replaceConflict', { id: meta.replacedBy })}</p>}
        </section>
    );
}

function Providers({ meta }: { meta: TargetRuntimeInfo }) {
    const t = useTranslations('extensions.inspector');
    if (meta.type === 'slot') {
        if (!meta.contributors.length) return <p className="text-muted-foreground">{t('emptySlot')}</p>;
        return (
            <section>
                <h4 className="font-medium">{t('contributors')}</h4>
                <ol className="mt-1 list-inside list-decimal space-y-1">
                    {meta.contributors.map(item => (
                        <li key={JSON.stringify([item.extensionId, item.id])}>
                            <code>{item.extensionId}@{item.extensionVersion}</code>
                            <div className="pl-4 text-muted-foreground">{item.id} · {t('priority')}: {item.priority}</div>
                        </li>
                    ))}
                </ol>
            </section>
        );
    }
    const provider = (id: string) => id === 'core' ? t('builtin') : id;
    const rows = [
        [t('provider'), provider(meta.currentProvider)],
        [t('hidden'), meta.hiddenBy],
        [t('disabled'), meta.disabledBy && [meta.disabledBy, meta.disabledReason].filter(Boolean).join(' · ')],
        [t('wrappers'), meta.wrappedBy.join(' → ')],
        [t('decorators'), meta.decoratedBy.join(' → ')],
        [t('modifiers'), meta.modifiedBy.join(' → ')],
    ];
    return (
        <dl className="space-y-1">
            {rows.map(([label, value]) => value && (
                <div key={label} className="flex items-baseline justify-between gap-3">
                    <dt className="shrink-0 text-muted-foreground">{label}</dt><dd className="text-right font-mono">{value}</dd>
                </div>
            ))}
            {meta.replacedBy && <div className="text-muted-foreground">{t('defaultProvider')}: {provider(meta.defaultProvider)} · {t('fallbackProvider')}: {provider(meta.fallbackProvider)}</div>}
        </dl>
    );
}

export function TargetDetails({ path, index, targets, label, onSelect, onSlot, onBack }: {
    path: TargetHit[];
    index: number;
    targets: TargetRuntimeInfo[];
    label: (id: string) => string;
    onSelect: (index: number) => void;
    onSlot: (id: string) => void;
    onBack: () => void;
}) {
    const t = useTranslations('extensions.inspector');
    const { id, instanceId, outerOnly } = path[index];
    const slots = RELATED_SLOTS[id] ?? [];
    const meta = targets.find(target => target.id === id);
    return (
        <>
            <div className="scrollbar flex max-h-[22dvh] shrink-0 flex-wrap items-center gap-1 overflow-y-auto border-b px-3 py-2">
                <Button type="button" size="sm" variant="ghost" className="text-xs" onClick={onBack}>
                    <ArrowLeft className="size-3.5" />{t('directory')}
                </Button>
                {path.length > 1 && path.map((hit, i) => (
                    <div key={hit.id + i} className="flex min-w-0 items-center gap-1">
                        <ChevronRight className="size-3 shrink-0 text-muted-foreground" />
                        <button type="button" aria-pressed={i === index} title={hit.id} onClick={() => onSelect(i)}
                            className={cn('pressable rounded-lg px-1.5 py-1.5 text-xs break-all hover:bg-muted', i === index ? 'bg-muted font-medium' : 'text-muted-foreground')}>
                            {label(hit.id)}
                        </button>
                    </div>
                )).reverse()}
            </div>
            <div key={id} className="scrollbar min-h-0 space-y-3 overflow-y-auto overscroll-contain p-4 text-xs leading-relaxed [overflow-wrap:anywhere]">
                <div>
                    <div className="flex items-center justify-between gap-2">
                        <h3 className="text-sm font-semibold">{label(id)}</h3>
                        <CopyButton text={id} label={t('copyId')} />
                    </div>
                    <code className="select-all text-muted-foreground">{id}</code>
                    {meta && <div className="mt-2 flex flex-wrap items-center gap-1.5">
                        <Badge variant="secondary">{t(`types.${meta.type}`)}</Badge>
                        <Badge variant="outline">{t('propsVersion', { version: meta.propsVersion })}</Badge>
                        {instanceId && <span className="text-muted-foreground">{t('instance')}: <code>{instanceId}</code></span>}
                    </div>}
                </div>
                {meta ? (
                    <>
                        {outerOnly && <p role="status" className="rounded-xl bg-muted px-3 py-2 text-muted-foreground">{t('outerOnly')}</p>}
                        {slots.length > 0 && (
                            <section className="space-y-1">
                                <h4 className="font-medium">{t('relatedSlots')}</h4>
                                {slots.map(slot => (
                                    <button key={slot} type="button" onClick={() => onSlot(slot)}
                                        className="action-row flex w-full items-center justify-between gap-2 rounded-lg bg-muted/60 px-2.5 py-2 text-left hover:bg-muted focus-visible:outline-2 focus-visible:outline-ring">
                                        <span>{label(slot)} <code className="text-muted-foreground">{slot}</code></span>
                                        <ChevronRight className="size-3.5 shrink-0" />
                                    </button>
                                ))}
                            </section>
                        )}
                        <Providers meta={meta} />
                        <div className="border-y py-2">
                            {Object.keys(meta.propsSchema).length ? (
                                <details>
                                    <summary className="action-row cursor-pointer py-1 font-medium">{t('propsSchema')} ({Object.keys(meta.propsSchema).length})</summary>
                                    <dl className="mt-1 space-y-1 font-mono">
                                        {Object.entries(meta.propsSchema).map(([key, type]) => (
                                            <div key={key}><dt>{key}</dt><dd className="pl-3 text-muted-foreground">{type}</dd></div>
                                        ))}
                                    </dl>
                                </details>
                            ) : <p className="text-muted-foreground">{t('emptyProps')}</p>}
                        </div>
                        <SDKExample meta={meta} />
                    </>
                ) : <p className="text-muted-foreground">{t('unregistered')}</p>}
            </div>
        </>
    );
}
