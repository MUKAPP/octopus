import { create } from 'zustand';

export interface DryRunIntent {
    requestId: number;
    attemptIndex?: number;
    protocol?: string;
    requestModel?: string;
    channelId?: number;
    extensionId?: string;
}

interface DryRunIntentState {
    intent: DryRunIntent | null;
    setIntent: (intent: DryRunIntent) => void;
    consumeIntent: () => DryRunIntent | null;
    clearIntent: () => void;
}

export const useDryRunIntentStore = create<DryRunIntentState>((set, get) => ({
    intent: null,
    setIntent: (intent) => set({ intent }),
    consumeIntent: () => {
        const current = get().intent;
        if (current) set({ intent: null });
        return current;
    },
    clearIntent: () => set({ intent: null }),
}));
