// shared/tabs-context.ts — the TypeScript view of the tabs context.
import { createContext, Signal } from '@garmi/core';

export interface TabsContext {
  active: Signal<string>;
  select: (id: string) => void;
}

export const TABS_CTX = createContext<TabsContext>('tabs');
