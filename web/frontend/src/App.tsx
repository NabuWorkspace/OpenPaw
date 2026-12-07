import { lazy, Suspense, useEffect, type ReactNode } from 'react';
import { BrowserRouter, Routes, Route, Navigate, useLocation } from 'react-router';
import { AuthProvider, useAuth } from './contexts/AuthContext';
import { DesignProvider } from './contexts/DesignContext';
import { ToastProvider } from './components/Toast';
import { Layout } from './components/Layout';
import { LoadingSpinner } from './components/LoadingSpinner';

const Login = lazy(() => import('./pages/Login').then(m => ({ default: m.Login })));
const Setup = lazy(() => import('./pages/Setup').then(m => ({ default: m.Setup })));
const Chat = lazy(() => import('./pages/Chat').then(m => ({ default: m.Chat })));
const Scheduler = lazy(() => import('./pages/Scheduler').then(m => ({ default: m.Scheduler })));
const Logs = lazy(() => import('./pages/Logs').then(m => ({ default: m.Logs })));
const Agents = lazy(() => import('./pages/Agents').then(m => ({ default: m.Agents })));
const AgentEdit = lazy(() => import('./pages/AgentEdit').then(m => ({ default: m.AgentEdit })));
const Settings = lazy(() => import('./pages/Settings').then(m => ({ default: m.Settings })));
const KnowledgeBase = lazy(() => import('./pages/KnowledgeBase').then(m => ({ default: m.KnowledgeBase })));
const HeartbeatMonitor = lazy(() => import('./pages/HeartbeatMonitor').then(m => ({ default: m.HeartbeatMonitor })));
const TodoLists = lazy(() => import('./pages/TodoLists').then(m => ({ default: m.TodoLists })));
const Inbox = lazy(() => import('./pages/Inbox').then(m => ({ default: m.Inbox })));

const pageTitles: Record<string, string> = {
  '/chat': 'Chat',
  '/agents': 'Agents',
  '/scheduler': 'Scheduler',
  '/logs': 'Logs',
  '/knowledge-base': 'Context',
  '/heartbeat': 'Heartbeat',
  '/todo-lists': 'Tasks',
  '/inbox': 'Inbox',
  '/settings': 'Settings',
  '/login': 'Login',
  '/setup': 'Setup',
};

function PageTitle() {
  const { pathname } = useLocation();

  useEffect(() => {
    const title = pageTitles[pathname]
      ?? pageTitles[pathname.replace(/\/[^/]+$/, '')]
      ?? 'OpenPaw';
    document.title = title === 'OpenPaw' ? title : `${title} ~ OpenPaw`;
  }, [pathname]);

  return null;
}

function ProtectedRoute({ children }: { children: ReactNode }) {
  const { isAuthenticated, isLoading } = useAuth();

  if (isLoading) {
    return <LoadingSpinner fullPage message="Loading..." />;
  }

  if (!isAuthenticated) {
    return <Navigate to="/login" replace />;
  }

  return <>{children}</>;
}

function AppRoutes() {
  return (
    <Suspense fallback={<LoadingSpinner fullPage message="Loading..." />}>
    <Routes>
      <Route path="/setup" element={<Setup />} />
      <Route path="/login" element={<Login />} />
      <Route
        element={
          <ProtectedRoute>
            <Layout />
          </ProtectedRoute>
        }
      >
        <Route path="/chat" element={<Chat />} />
        <Route path="/chat/:threadId" element={<Chat />} />
        <Route path="/agents" element={<Agents />} />
        <Route path="/agents/:slug" element={<AgentEdit />} />
        <Route path="/scheduler" element={<Scheduler />} />
        <Route path="/logs" element={<Logs />} />
        <Route path="/knowledge-base" element={<KnowledgeBase />} />
        <Route path="/context" element={<Navigate to="/knowledge-base" replace />} />
        <Route path="/heartbeat" element={<HeartbeatMonitor />} />
        <Route path="/todo-lists" element={<TodoLists />} />
        <Route path="/inbox" element={<Inbox />} />
        <Route path="/settings" element={<Settings />} />
      </Route>
      <Route path="*" element={<Navigate to="/chat" replace />} />
    </Routes>
    </Suspense>
  );
}

function App() {
  return (
    <BrowserRouter>
      <PageTitle />
      <DesignProvider>
        <ToastProvider>
          <AuthProvider>
            <AppRoutes />
          </AuthProvider>
        </ToastProvider>
      </DesignProvider>
    </BrowserRouter>
  );
}

export default App;
