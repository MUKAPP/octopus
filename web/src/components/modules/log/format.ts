/**
 * 格式化毫秒耗时：小于 1 秒显示 ms，否则显示秒
 */
export function formatDuration(ms: number): string {
    if (ms < 1000) return `${ms}ms`;
    return `${(ms / 1000).toFixed(2)}s`;
}

/** 1024 进制的 IEC 标准符号：B/KiB/MiB/GiB，避免与十进制 kB 混淆。 */
const BYTE_UNITS = [
    { symbol: 'B', divisor: 1, maximumFractionDigits: 0 },
    { symbol: 'KiB', divisor: 1024, maximumFractionDigits: 1 },
    { symbol: 'MiB', divisor: 1024 ** 2, maximumFractionDigits: 1 },
    { symbol: 'GiB', divisor: 1024 ** 3, maximumFractionDigits: 1 },
] as const;

/** 按当前语言格式化字节数并附 IEC 符号；超出已知量级时停在 GiB 档继续换算。 */
export function formatBytes(bytes: number, locale: string): string {
    if (!Number.isFinite(bytes) || bytes < 0) return '—';
    let chosen: (typeof BYTE_UNITS)[number] = BYTE_UNITS[0];
    for (const candidate of BYTE_UNITS) {
        if (bytes >= candidate.divisor) chosen = candidate;
    }
    const scaled = bytes / chosen.divisor;
    const maximumFractionDigits = Number.isInteger(scaled) ? 0 : chosen.maximumFractionDigits;
    return `${new Intl.NumberFormat(locale, { maximumFractionDigits }).format(scaled)} ${chosen.symbol}`;
}
