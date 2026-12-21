import { create } from 'zustand';
import type { ToolbarPage } from './view-options-store';

interface SearchState {
    searchTerms: Partial<Record<ToolbarPage, string>>;
    expandedPage: ToolbarPage | null;
    getSearchTerm: (page: ToolbarPage) => string;
    setSearchTerm: (page: ToolbarPage, term: string) => void;
    setExpandedPage: (page: ToolbarPage | null) => void;
}

export const useSearchStore = create<SearchState>((set, get) => ({
    searchTerms: {},
    expandedPage: null,
    getSearchTerm: (page) => get().searchTerms[page] || '',
    setSearchTerm: (page, term) => set((state) => ({
        searchTerms: { ...state.searchTerms, [page]: term }
    })),
    setExpandedPage: (page) => set({ expandedPage: page }),
}));
