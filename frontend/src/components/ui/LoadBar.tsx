interface LoadBarProps {
  pct: number;
  width?: string;
}

export function LoadBar({ pct, width = 'w-28' }: LoadBarProps) {
  return (
    <div className={`flex items-center gap-1.5 ${width}`}>
      <div className="flex-1 h-1.5 bg-gray-700 rounded-full overflow-hidden">
        <div
          className="h-full bg-amber-500 rounded-full"
          style={{ width: `${Math.min(pct, 100)}%` }}
        />
      </div>
      <span className="text-xs text-gray-400 w-9 text-right">{pct.toFixed(1)}%</span>
    </div>
  );
}
