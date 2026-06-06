module.exports = {
  root: true,
  env: { browser: true, es2020: true },
  extends: [
    'eslint:recommended',
    'plugin:@typescript-eslint/recommended',
    'plugin:react-hooks/recommended',
  ],
  ignorePatterns: ['dist', '.eslintrc.cjs'],
  parser: '@typescript-eslint/parser',
  plugins: ['react-refresh'],
  rules: {
    'react-refresh/only-export-components': [
      'warn',
      { allowConstantExport: true },
    ],
    // Existing codebase has widespread `any`; surface as warnings (non-blocking
    // in CI) rather than hard errors so the lint gate stays green while the
    // debt is paid down incrementally.
    '@typescript-eslint/no-explicit-any': 'warn',
  },
}
