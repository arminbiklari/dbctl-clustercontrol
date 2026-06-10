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
  });

  afterEach(() => {
    vi.unstubAllGlobals();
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
});
