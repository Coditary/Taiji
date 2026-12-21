import { createContext, useContext, type ReactNode } from 'react';
import { DEFAULT_APPEARANCE, type AppearancePrefs } from './appearance';

const AppearanceContext = createContext<AppearancePrefs>(DEFAULT_APPEARANCE);

export function AppearanceProvider({ value, children }: { value: AppearancePrefs; children: ReactNode }) {
  return <AppearanceContext.Provider value={value}>{children}</AppearanceContext.Provider>;
}

export function useAppearance(): AppearancePrefs {
  return useContext(AppearanceContext);
}