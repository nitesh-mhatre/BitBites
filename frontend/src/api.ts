export type AuthUser = {
  id: number;
  username: string;
  isAdmin: boolean;
  createdAt: string;
};

declare const process: {
  env: {
    EXPO_PUBLIC_API_URL?: string;
  };
};

type AuthResponse = {
  token: string;
  user: AuthUser;
};

const API_URL = process.env.EXPO_PUBLIC_API_URL ?? "http://localhost:8080";

async function request<T>(
  path: string,
  options: RequestInit = {},
  token?: string | null
): Promise<T> {
  const headers = new Headers(options.headers);
  headers.set("Content-Type", "application/json");
  if (token) {
    headers.set("Authorization", `Bearer ${token}`);
  }

  const response = await fetch(`${API_URL}${path}`, {
    ...options,
    headers
  });

  if (response.status === 204) {
    return undefined as T;
  }

  const payload = await response.json();
  if (!response.ok) {
    throw new Error(payload.error ?? "Request failed");
  }
  return payload as T;
}

export async function getBootstrapState() {
  return request<{ needsAdmin: boolean }>("/api/auth/bootstrap");
}

export async function register(username: string, password: string, token?: string | null) {
  return request<{ user: AuthUser }>(
    "/api/auth/register",
    {
      method: "POST",
      body: JSON.stringify({ username, password })
    },
    token
  );
}

export async function login(username: string, password: string) {
  return request<AuthResponse>("/api/auth/login", {
    method: "POST",
    body: JSON.stringify({ username, password })
  });
}

export async function me(token: string) {
  return request<{ user: AuthUser }>("/api/auth/me", {}, token);
}

export async function logout(token: string) {
  return request<void>("/api/auth/logout", { method: "POST" }, token);
}
