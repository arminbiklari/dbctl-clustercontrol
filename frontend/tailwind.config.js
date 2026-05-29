/** @type {import('tailwindcss').Config} */
export default {
  content: [
    "./index.html",
    "./src/**/*.{js,ts,jsx,tsx}",
  ],
  theme: {
    extend: {
      colors: {
        'db-bg': '#0f1117',
        'db-surface': '#1a1d27',
        'db-border': '#2a2d3a',
        'db-accent': '#4f8ef7',
        'db-accent2': '#7c3aed',
        'db-success': '#22c55e',
        'db-warning': '#f59e0b',
        'db-danger': '#ef4444',
        'db-text': '#e2e8f0',
        'db-muted': '#64748b',
      },
    },
  },
  plugins: [],
}
