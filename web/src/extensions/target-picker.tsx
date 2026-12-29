import { useEffect, useState } from 'react';
import { useTranslations } from 'use-intl';

export interface TargetHit {
    id: string;
    instanceId?: string;
    outerOnly?: boolean;
}

const boundary = '[data-octopus-id],[data-octopus-slot]';
const panel = '[data-octopus-inspector]';

function targetId(element: Element) {
    return element.getAttribute('data-octopus-slot') ?? element.getAttribute('data-octopus-id')!;
}

const controls = 'button, a[href], input, textarea, select, [role="button"], [role="switch"], [role="combobox"], [role="tab"]';

// 未开放的小控件仍可命中，但不能把外层页面的操作误当作该控件的操作。
function resolveHit(hit: Element) {
    const el = hit.closest(boundary);
    if (!el) return null;
    const id = targetId(el);
    const control = hit.closest(controls);
    const nestedControl = control && control !== el && el.contains(control) && !el.hasAttribute('data-octopus-slot') &&
        !['core.channel.card.actions', 'core.settings.theme', 'core.settings.language', 'core.channel.paramAppend'].includes(id);
    const broad = id.startsWith('core.page.') || id.startsWith('core.layout.');
    const highlight = nestedControl ? control : broad ? hit : el;
    return { el, id, highlight, outerOnly: Boolean(nestedControl || (broad && hit !== el)) };
}

// 只保留公开标识，不持有可能已经卸载的页面节点或读取组件内容。
function targetPath(start: Element, outerOnly: boolean) {
    const path: TargetHit[] = [];
    for (let el: Element | null = start; el; el = el.parentElement?.closest(boundary) ?? null) {
        const id = targetId(el);
        if (path.at(-1)?.id === id) continue;
        path.push({ id, instanceId: el.getAttribute('data-octopus-instance') ?? undefined });
    }
    path[0].outerOnly = outerOnly;
    return path;
}

// display: contents 以及移动端导航的外层没有盒子，取命中分支上最大的有效子盒子。
function getBounds(el: Element, hit: Element) {
    const rect = el.getBoundingClientRect();
    if (rect.width && rect.height) return rect;
    let bounds = rect;
    for (let child: Element | null = hit; child && child !== el; child = child.parentElement) {
        const box = child.getBoundingClientRect();
        if (box.width && box.height) bounds = box;
    }
    return bounds;
}

export function TargetPicker({ onPick }: { onPick: (path: TargetHit[]) => void }) {
    const t = useTranslations('extensions.inspector');
    const [hover, setHover] = useState<{ id: string; rect: DOMRect; outerOnly: boolean } | null>(null);
    const [missed, setMissed] = useState(false);

    useEffect(() => {
        let point: { x: number; y: number } | undefined;
        let frame = 0;
        const update = () => {
            frame = 0;
            const hit = point && document.elementFromPoint(point.x, point.y);
            if (!hit || hit.closest(panel)) {
                setHover(null);
                return;
            }
            const target = resolveHit(hit);
            setHover(target ? { id: target.id, rect: getBounds(target.highlight, hit), outerOnly: target.outerOnly } : null);
        };
        const schedule = () => {
            if (!frame) frame = requestAnimationFrame(update);
        };
        const move = (event: PointerEvent) => {
            point = { x: event.clientX, y: event.clientY };
            schedule();
        };
        // 在 pointerdown 阶段阻止下拉菜单和表单获得焦点；触屏滑动仍可滚动页面。
        const intercept = (event: Event) => {
            if (!(event.target instanceof Element) || event.target.closest(panel)) return;
            event.stopPropagation();
            if (event.cancelable && event.type !== 'touchstart') event.preventDefault();
        };
        // 等 click 被拦截后再卸载，避免同一次手势的 click 落在原按钮上。
        const pick = (event: MouseEvent) => {
            if (!(event.target instanceof Element) || event.target.closest(panel)) return;
            intercept(event);
            const target = resolveHit(event.target);
            if (target) onPick(targetPath(target.el, target.outerOnly));
            else setMissed(true);
        };
        window.addEventListener('pointermove', move, true);
        window.addEventListener('scroll', schedule, true);
        window.addEventListener('resize', schedule);
        window.addEventListener('pointerdown', intercept, true);
        window.addEventListener('touchstart', intercept, true);
        window.addEventListener('click', pick, true);
        return () => {
            cancelAnimationFrame(frame);
            window.removeEventListener('pointermove', move, true);
            window.removeEventListener('scroll', schedule, true);
            window.removeEventListener('resize', schedule);
            window.removeEventListener('pointerdown', intercept, true);
            window.removeEventListener('touchstart', intercept, true);
            window.removeEventListener('click', pick, true);
        };
    }, [onPick]);

    return (
        <>
            {hover && (
                <div aria-hidden="true" className="pointer-events-none fixed z-[9990] rounded-lg border-2 border-primary bg-primary/10"
                    style={{ top: hover.rect.top, left: hover.rect.left, width: hover.rect.width, height: hover.rect.height }}>
                    <code className="fixed w-fit max-w-[min(18rem,var(--overlay-width))] truncate rounded-md bg-primary px-2 py-1 text-xs text-primary-foreground shadow"
                        style={{ top: Math.max(0, hover.rect.top - 26), left: `clamp(4px, ${hover.rect.left}px, calc(100vw - 18rem - 4px))` }}>
                        {hover.outerOnly ? t('outerTarget', { id: hover.id }) : hover.id}
                    </code>
                </div>
            )}
            <span role="status" className="min-w-0 text-xs">{t(missed ? 'missed' : 'picking')}</span>
        </>
    );
}
