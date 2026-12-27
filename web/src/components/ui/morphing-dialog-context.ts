import React, { useContext } from 'react';

export type MorphingDialogContextType = {
  isOpen: boolean;
  setIsOpen: React.Dispatch<React.SetStateAction<boolean>>;
  uniqueId: string;
  triggerRef: React.RefObject<HTMLDivElement | null>;
  /**
   * 是否渲染了 MorphingDialogDescription。
   * 用于只在描述块真实存在时才输出 aria-describedby，避免指向不存在的 id。
   */
  hasDescription: boolean;
  setHasDescription: React.Dispatch<React.SetStateAction<boolean>>;
};

export const MorphingDialogContext =
  React.createContext<MorphingDialogContextType | null>(null);

export function useMorphingDialog() {
  const context = useContext(MorphingDialogContext);
  if (!context) {
    throw new Error(
      'useMorphingDialog must be used within a MorphingDialogProvider'
    );
  }
  return context;
}
