import { createTheme } from '@mui/material/styles';

// dbctl dark theme — matches the existing Tailwind CSS variables
export const dbctlTheme = createTheme({
  palette: {
    mode: 'dark',
    primary:   { main: '#4f8ef7', light: '#6fa3f9', dark: '#2a6dd9' },
    secondary: { main: '#a78bfa' },
    success:   { main: '#22c55e' },
    warning:   { main: '#f59e0b' },
    error:     { main: '#ef4444' },
    background: {
      default: '#0f1117',
      paper:   '#13161f',
    },
    text: {
      primary:   '#e2e8f0',
      secondary: '#64748b',
    },
    divider: '#1e2130',
  },
  typography: {
    fontFamily: '"Inter", "Roboto", "Helvetica Neue", Arial, sans-serif',
    h6:     { fontWeight: 600 },
    subtitle2: { fontWeight: 600, letterSpacing: '0.06em', textTransform: 'uppercase', fontSize: '0.7rem' },
  },
  shape: { borderRadius: 8 },
  components: {
    MuiPaper: {
      styleOverrides: {
        root: {
          backgroundImage: 'none',
          backgroundColor: '#13161f',
          border: '1px solid #1e2130',
        },
      },
    },
    MuiCard: {
      styleOverrides: {
        root: {
          backgroundImage: 'none',
          backgroundColor: '#13161f',
          border: '1px solid #1e2130',
        },
      },
    },
    MuiButton: {
      styleOverrides: {
        root: { textTransform: 'none', fontWeight: 500 },
        sizeSmall: { fontSize: '0.75rem' },
      },
    },
    MuiTableCell: {
      styleOverrides: {
        root: { borderColor: '#1e2130' },
        head: { color: '#64748b', fontSize: '0.7rem', fontWeight: 600, textTransform: 'uppercase', letterSpacing: '0.05em' },
      },
    },
    MuiChip: {
      styleOverrides: { root: { borderRadius: 4 } },
    },
    MuiDialog: {
      styleOverrides: {
        paper: { backgroundImage: 'none', backgroundColor: '#13161f', border: '1px solid #1e2130' },
      },
    },
    MuiTooltip: {
      styleOverrides: {
        tooltip: { backgroundColor: '#1e2130', fontSize: '0.75rem', border: '1px solid #2a2d3a' },
      },
    },
    MuiLinearProgress: {
      styleOverrides: {
        root: { borderRadius: 4, backgroundColor: '#1e2130' },
      },
    },
  },
});
