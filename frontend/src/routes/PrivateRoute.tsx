import { Navigate, Outlet, useLocation } from 'react-router-dom';
import { useAuthStore } from '@/stores/auth';

function Splash() {
  return (
    <div className="min-h-screen bg-db-bg flex items-center justify-center">
      <div className="w-6 h-6 border-2 border-db-border border-t-db-accent rounded-full animate-spin" />
    </div>
  );
}

export function PrivateRoute() {
  const { isAuthenticated, mustChangePassword, initializing } = useAuthStore();
  const location = useLocation();

  if (initializing) return <Splash />;

  if (!isAuthenticated) {
    return <Navigate to="/login" state={{ from: location }} replace />;
  }

  if (mustChangePassword && location.pathname !== '/change-password') {
    return <Navigate to="/change-password" replace />;
  }

  return <Outlet />;
}
