import React, { ReactNode } from 'react';

interface LayoutProps {
  sidebarContent: ReactNode;
  mainContent: ReactNode;
}

function Layout({ sidebarContent, mainContent }: LayoutProps) {
  return (
    <div className="flex h-screen bg-db-bg text-db-text">
      {/* Sidebar */}
      <aside className="w-64 bg-db-surface border-r border-db-border flex flex-col overflow-hidden">
        {sidebarContent}
      </aside>

      {/* Main content */}
      <main className="flex-1 flex flex-col overflow-hidden">
        {mainContent}
      </main>
    </div>
  );
}

export default Layout;
