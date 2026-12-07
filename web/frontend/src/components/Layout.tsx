import { Outlet } from 'react-router';
import { Sidebar } from './Sidebar';
import { BottomNav } from './BottomNav';
import { BackgroundImage } from './BackgroundImage';
import { ActivityDock } from './ActivityDock';
import { ViewTogglesProvider } from '../contexts/ViewTogglesContext';
import { useViewToggles } from '../contexts/viewToggles';
import { useAppViewport } from '../hooks/useAppViewport';
import { HotkeysProvider } from '../contexts/HotkeysContext';
import { CommandPalette } from './CommandPalette';

function LayoutInner() {
  const { sidebar, toggle } = useViewToggles();
  useAppViewport();

  return (
    <div className="flex op-app-shell bg-surface-0 overflow-hidden relative">
      <BackgroundImage />
      <a href="#main-content" className="sr-only focus:not-sr-only focus:fixed focus:top-2 focus:left-2 focus:z-[100] focus:px-4 focus:py-2 focus:rounded-lg focus:bg-accent-primary focus:text-white focus:text-sm focus:font-semibold">
        Skip to content
      </a>
      <Sidebar collapsed={!sidebar} onToggle={() => toggle('sidebar')} />
      <main
        id="main-content"
        className="flex-1 flex flex-col overflow-hidden op-bottom-nav-space relative z-[1] min-w-0"
      >
        <Outlet />
      </main>
      <BottomNav />
      <ActivityDock />
      <CommandPalette />
    </div>
  );
}

export function Layout() {
  return (
    <ViewTogglesProvider>
      <HotkeysProvider>
        <LayoutInner />
      </HotkeysProvider>
    </ViewTogglesProvider>
  );
}
