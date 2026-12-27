export function invalidConfigField(schema: Record<string, unknown> | undefined, config: Record<string, unknown>) {
    const properties = (schema?.properties ?? {}) as Record<string, {
        type?: string; min?: number; minimum?: number; max?: number; maximum?: number;
    }>;
    for (const [key, rule] of Object.entries(properties)) {
        if (!Object.hasOwn(config, key) || (rule?.type !== 'integer' && rule?.type !== 'number')) continue;
        const value = config[key];
        if (typeof value !== 'number' || !Number.isFinite(value) || (rule.type === 'integer' && !Number.isInteger(value))
            || value < (rule.min ?? rule.minimum ?? -Infinity) || value > (rule.max ?? rule.maximum ?? Infinity)) {
            return key;
        }
    }
    if (Array.isArray(schema?.constraints)) {
        for (const { left, op, right } of schema.constraints) {
            const a = config[left], b = config[right];
            if (typeof a !== 'number' || typeof b !== 'number') continue;
            if ((op === '<' && a >= b) || (op === '<=' && a > b) || (op === '>' && a <= b) || (op === '>=' && a < b)) {
                return [left, op, right].join(' ');
            }
        }
    }
}
