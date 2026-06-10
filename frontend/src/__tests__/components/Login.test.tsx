import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { render, screen, fireEvent, waitFor } from '@testing-library/react';
import Login from '@/components/Login';

vi.mock('@/stores/auth', () => ({
  useAuthStore: vi.fn(),
}));

import { useAuthStore } from '@/stores/auth';

describe('Login', () => {
  const mockLogin = vi.fn();

  beforeEach(() => {
    vi.clearAllMocks();
    vi.mocked(useAuthStore).mockReturnValue({ login: mockLogin } as any);
    vi.stubGlobal('fetch', vi.fn().mockResolvedValue({
      json: vi.fn().mockResolvedValue({ oidc_enabled: false }),
    }));
    // Reset URL between tests (sso_error cases mutate it).
    window.history.replaceState({}, '', '/login');
  });

  afterEach(() => {
    vi.unstubAllGlobals();
    window.history.replaceState({}, '', '/login');
  });

  it('renders username and password inputs and a sign-in button', () => {
    render(<Login />);
    expect(screen.getByPlaceholderText(/admin/i)).toBeInTheDocument();
    expect(screen.getByPlaceholderText(/your password/i)).toBeInTheDocument();
    expect(screen.getByRole('button', { name: /sign in/i })).toBeInTheDocument();
  });

  it('shows error when fields are empty', async () => {
    render(<Login />);
    fireEvent.click(screen.getByRole('button', { name: /sign in/i }));
    await waitFor(() => {
      expect(screen.getByText(/username and password are required/i)).toBeInTheDocument();
    });
    expect(mockLogin).not.toHaveBeenCalled();
  });

  it('calls login with the entered credentials', async () => {
    mockLogin.mockResolvedValueOnce(undefined);
    render(<Login />);

    fireEvent.change(screen.getByPlaceholderText(/admin/i), { target: { value: 'jane' } });
    fireEvent.change(screen.getByPlaceholderText(/your password/i), { target: { value: 'hunter2hunter2' } });
    fireEvent.click(screen.getByRole('button', { name: /sign in/i }));

    await waitFor(() => {
      expect(mockLogin).toHaveBeenCalledWith('jane', 'hunter2hunter2');
    });
  });

  it('shows an error on invalid credentials (401)', async () => {
    mockLogin.mockRejectedValueOnce({ response: { status: 401 } });
    render(<Login />);

    fireEvent.change(screen.getByPlaceholderText(/admin/i), { target: { value: 'jane' } });
    fireEvent.change(screen.getByPlaceholderText(/your password/i), { target: { value: 'wrongpassword1' } });
    fireEvent.click(screen.getByRole('button', { name: /sign in/i }));

    await waitFor(() => {
      expect(screen.getByText(/invalid username or password/i)).toBeInTheDocument();
    });
  });

  it('shows a loading state while signing in', async () => {
    mockLogin.mockReturnValueOnce(new Promise(() => {}));
    render(<Login />);

    fireEvent.change(screen.getByPlaceholderText(/admin/i), { target: { value: 'jane' } });
    fireEvent.change(screen.getByPlaceholderText(/your password/i), { target: { value: 'hunter2hunter2' } });
    fireEvent.click(screen.getByRole('button', { name: /sign in/i }));

    expect(screen.getByRole('button', { name: /signing in/i })).toBeInTheDocument();
  });

  describe('SSO error handling', () => {
    it.each([
      ['not_provisioned', /not authorized/i],
      ['invalid_token', /sso authentication failed/i],
      ['internal', /sso login error/i],
      ['something_else', /sso login failed/i],
    ])('shows a specific banner for sso_error=%s and clears the query', async (code, matcher) => {
      window.history.replaceState({}, '', `/login?sso_error=${code}`);
      render(<Login />);

      await waitFor(() => {
        expect(screen.getByText(matcher as RegExp)).toBeInTheDocument();
      });
      // The query string is stripped so a reload doesn't re-show the error.
      expect(window.location.search).toBe('');
    });

    // spyOnSSONav swaps window.location for a stub that captures href assignments
    // (jsdom can't actually navigate). It preserves the current pathname/search so
    // Login's useEffect still reads the sso_error already set on the URL.
    function spyOnSSONav() {
      const hrefs: string[] = [];
      const original = Object.getOwnPropertyDescriptor(window, 'location');
      const { pathname, search } = window.location;
      Object.defineProperty(window, 'location', {
        configurable: true,
        value: { pathname, search, set href(v: string) { hrefs.push(v); } },
      });
      return { hrefs, restore: () => { if (original) Object.defineProperty(window, 'location', original); } };
    }

    it('uses the seamless begin URL when there is no error', async () => {
      vi.stubGlobal('fetch', vi.fn().mockResolvedValue({
        json: vi.fn().mockResolvedValue({ oidc_enabled: true }),
      }));
      window.history.replaceState({}, '', '/login');
      const { hrefs, restore } = spyOnSSONav();
      try {
        render(<Login />);
        fireEvent.click(await screen.findByRole('button', { name: /login with sso/i }));
        expect(hrefs.at(-1)).toBe('/api/v1/auth/oidc/begin');
      } finally {
        restore();
      }
    });

    it('forces prompt=login on the begin URL after an SSO error', async () => {
      vi.stubGlobal('fetch', vi.fn().mockResolvedValue({
        json: vi.fn().mockResolvedValue({ oidc_enabled: true }),
      }));
      window.history.replaceState({}, '', '/login?sso_error=not_provisioned');
      const { hrefs, restore } = spyOnSSONav();
      try {
        render(<Login />);
        // The error banner is set from the captured search, so the button switches.
        await screen.findByText(/not authorized/i);
        fireEvent.click(await screen.findByRole('button', { name: /login with sso/i }));
        expect(hrefs.at(-1)).toBe('/api/v1/auth/oidc/begin?prompt=login');
      } finally {
        restore();
      }
    });
  });
});
