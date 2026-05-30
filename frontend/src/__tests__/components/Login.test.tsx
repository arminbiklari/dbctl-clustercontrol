import { describe, it, expect, vi, beforeEach } from 'vitest';
import { render, screen, fireEvent, waitFor } from '@testing-library/react';
import Login from '@/components/Login';

vi.mock('@/stores/auth', () => ({
  useAuthStore: vi.fn(),
}));

import { useAuthStore } from '@/stores/auth';

describe('Login', () => {
  const mockSetAuth = vi.fn();

  beforeEach(() => {
    vi.clearAllMocks();
    vi.mocked(useAuthStore).mockReturnValue({ setAuth: mockSetAuth } as any);
  });

  it('renders login form', () => {
    render(<Login />);
    expect(screen.getByPlaceholderText(/enter your username/i)).toBeInTheDocument();
    expect(screen.getByPlaceholderText(/enter your password/i)).toBeInTheDocument();
    expect(screen.getByRole('button', { name: /sign in/i })).toBeInTheDocument();
  });

  it('shows demo mode notice', () => {
    render(<Login />);
    expect(screen.getByText(/demo mode/i)).toBeInTheDocument();
  });

  it('shows error when username is empty', async () => {
    render(<Login />);
    const submitBtn = screen.getByRole('button', { name: /sign in/i });
    fireEvent.click(submitBtn);

    await waitFor(() => {
      expect(screen.getByText(/username and password are required/i)).toBeInTheDocument();
    });
  });

  it('shows error when password is empty', async () => {
    render(<Login />);
    fireEvent.change(screen.getByPlaceholderText(/enter your username/i), {
      target: { value: 'admin' },
    });
    fireEvent.click(screen.getByRole('button', { name: /sign in/i }));

    await waitFor(() => {
      expect(screen.getByText(/username and password are required/i)).toBeInTheDocument();
    });
  });

  it('calls setAuth with user and token on successful login', async () => {
    render(<Login />);

    fireEvent.change(screen.getByPlaceholderText(/enter your username/i), {
      target: { value: 'admin' },
    });
    fireEvent.change(screen.getByPlaceholderText(/enter your password/i), {
      target: { value: 'password' },
    });
    fireEvent.click(screen.getByRole('button', { name: /sign in/i }));

    await waitFor(() => {
      expect(mockSetAuth).toHaveBeenCalledWith(
        expect.objectContaining({ username: 'admin', role: 'admin' }),
        expect.stringContaining('demo-token-')
      );
    });
  });

  it('disables button and shows loading during login', async () => {
    render(<Login />);

    fireEvent.change(screen.getByPlaceholderText(/enter your username/i), {
      target: { value: 'admin' },
    });
    fireEvent.change(screen.getByPlaceholderText(/enter your password/i), {
      target: { value: 'password' },
    });
    fireEvent.click(screen.getByRole('button', { name: /sign in/i }));

    expect(screen.getByText(/signing in/i)).toBeInTheDocument();
  });
});
