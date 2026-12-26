export function isSafeUIMode(): boolean {
    if (typeof window === 'undefined') return false;
    try {
        return new URLSearchParams(window.location.search).get('safe-ui') === '1';
    } catch {
        return false;
    }
}

export function enterSafeUIMode(): void {
    if (typeof window === 'undefined') return;
    const url = new URL(window.location.href);
    url.searchParams.set('safe-ui', '1');
    window.location.assign(url.toString());
}

export function exitSafeUIMode(): void {
    if (typeof window === 'undefined') return;
    const url = new URL(window.location.href);
    url.searchParams.delete('safe-ui');
    window.location.assign(url.toString());
}
