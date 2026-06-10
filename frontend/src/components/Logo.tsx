import { APP_VERSION } from '@/constants/version';

interface LogoProps {
  size?: number;
  variant?: 'full' | 'icon';
  className?: string;
  showVersion?: boolean;
}

export default function Logo({ size = 32, variant = 'full', className = '', showVersion = false }: LogoProps) {
  const iconSize = size;

  return (
    <div className={`inline-flex items-center gap-2 ${className}`}>
      {/* Database cylinder icon */}
      <svg
        width={iconSize}
        height={iconSize}
        viewBox="0 0 32 32"
        fill="none"
        xmlns="http://www.w3.org/2000/svg"
      >
        <defs>
          <linearGradient id="dbctlGrad" x1="0%" y1="0%" x2="100%" y2="100%">
            <stop offset="0%" stopColor="#4f8ef7" />
            <stop offset="100%" stopColor="#a78bfa" />
          </linearGradient>
        </defs>
        {/* Cylinder body */}
        <ellipse cx="16" cy="9" rx="12" ry="4" fill="url(#dbctlGrad)" opacity="0.9" />
        <rect x="4" y="9" width="24" height="14" fill="url(#dbctlGrad)" opacity="0.7" />
        <ellipse cx="16" cy="23" rx="12" ry="4" fill="url(#dbctlGrad)" opacity="0.85" />
        {/* Middle stripe */}
        <ellipse cx="16" cy="16" rx="12" ry="3.5" fill="url(#dbctlGrad)" opacity="0.5" />
        {/* Lightning bolt (control) */}
        <path
          d="M19 8 L14 16 H18 L13 24 L21 14 H17 Z"
          fill="white"
          opacity="0.95"
        />
      </svg>

      {/* Wordmark */}
      {variant === 'full' && (
        <div style={{ lineHeight: 1, userSelect: 'none' }}>
          <div>
            <span
              style={{
                fontSize: size * 0.56,
                fontWeight: 800,
                background: 'linear-gradient(135deg, #4f8ef7, #a78bfa)',
                WebkitBackgroundClip: 'text',
                WebkitTextFillColor: 'transparent',
                backgroundClip: 'text',
                letterSpacing: '-0.02em',
              }}
            >
              db
            </span>
            <span
              style={{
                fontSize: size * 0.56,
                fontWeight: 400,
                color: '#94a3b8',
                letterSpacing: '0.02em',
              }}
            >
              ctl
            </span>
          </div>
          {showVersion && (
            <div
              style={{
                fontSize: size * 0.25,
                color: '#64748b',
                fontWeight: 400,
                letterSpacing: '0.05em',
                marginTop: '-2px',
              }}
            >
              v{APP_VERSION}
            </div>
          )}
        </div>
      )}
    </div>
  );
}
