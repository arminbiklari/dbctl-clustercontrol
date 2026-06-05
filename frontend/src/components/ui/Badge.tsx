import React from 'react';

export type BadgeVariant = 'default' | 'success' | 'warning' | 'danger' | 'info' | 'purple';

const variantClass: Record<BadgeVariant, string> = {
  default: 'bg-gray-700 text-gray-300',
  success: 'bg-green-900/40 text-green-300',
  warning: 'bg-orange-900/40 text-orange-300',
  danger:  'bg-red-900/40 text-red-300',
  info:    'bg-blue-900/40 text-blue-300',
  purple:  'bg-purple-900/40 text-purple-300',
};

interface BadgeProps {
  children: React.ReactNode;
  variant?: BadgeVariant;
  className?: string;
}

export function Badge({ children, variant = 'default', className }: BadgeProps) {
  return (
    <span
      className={[
        'inline-block text-xs px-1.5 py-0.5 rounded font-medium',
        variantClass[variant],
        className ?? '',
      ].filter(Boolean).join(' ')}
    >
      {children}
    </span>
  );
}
