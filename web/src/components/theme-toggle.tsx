'use client';

import * as React from 'react';
import { useTheme } from 'next-themes';
import { Moon, Sun } from 'lucide-react';
import { Button } from './ui/button';

export function ThemeToggle() {
  const { theme, setTheme, resolvedTheme } = useTheme();
  const mounted = React.useSyncExternalStore(
    () => () => {},
    () => true,
    () => false,
  );
  const current = mounted ? (theme ?? 'system') : 'system';
  // The button toggles light/dark directly (system remains available in Settings).
  const effective = mounted ? (resolvedTheme ?? 'light') : 'light';
  const next = effective === 'dark' ? 'light' : 'dark';
  const label = `Switch to ${next} theme`;
  return (
    <Button variant="ghost" size="icon" aria-label={label} title={`Theme: ${current} (switch to ${next})`} onClick={() => setTheme(next)}>
      {effective === 'dark' ? <Moon className="h-4 w-4" /> : <Sun className="h-4 w-4" />}
    </Button>
  );
}
