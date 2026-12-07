export interface ApiFetchOptions extends RequestInit {
  /** Request timeout in milliseconds (defaults to 30s). Set 0 to disable. */
  timeoutMs?: number;
  /** Skip triggering the global 401 listener (e.g. during auth status check or login). */
  skipUnauthorizedHandler?: boolean;
}

export interface ApiResult<T = Record<string, unknown>> {
  ok: boolean;
  status: number;
  data: T | null;
  errorMessage: string;
}

type UnauthorizedListener = () => void;
let unauthorizedListener: UnauthorizedListener | null = null;

export function registerUnauthorizedHandler(fn: UnauthorizedListener | null) {
  unauthorizedListener = fn;
}

/**
 * Unified JSON API client with AbortController timeout, reverse-proxy non-JSON
 * error protection (e.g. 502/504 HTML pages), and global 401 session-expiry handling.
 */
export async function apiFetch<T = Record<string, unknown>>(
  url: string,
  options: ApiFetchOptions = {}
): Promise<ApiResult<T>> {
  const {
    timeoutMs = 30_000,
    skipUnauthorizedHandler = false,
    signal: callerSignal,
    ...init
  } = options;

  const controller = new AbortController();
  let timeoutId: number | undefined;
  let onCallerAbort: (() => void) | undefined;

  if (callerSignal) {
    if (callerSignal.aborted) {
      controller.abort(callerSignal.reason);
    } else {
      onCallerAbort = () => controller.abort(callerSignal.reason);
      callerSignal.addEventListener("abort", onCallerAbort, { once: true });
    }
  }

  if (timeoutMs > 0 && typeof window !== "undefined") {
    timeoutId = window.setTimeout(() => {
      controller.abort(new DOMException("Request timed out", "TimeoutError"));
    }, timeoutMs);
  }

  try {
    const response = await fetch(url, {
      credentials: "include",
      ...init,
      signal: controller.signal,
    });

    if (response.status === 401 && !skipUnauthorizedHandler && unauthorizedListener) {
      unauthorizedListener();
    }

    const contentType = (response.headers.get("content-type") || "").toLowerCase();
    let data: T | null = null;
    let errorMessage = "";

    if (response.status !== 204) {
      const text = await response.text();
      const trimmed = text.trim();
      if (trimmed.length > 0) {
        if (
          contentType.includes("application/json") ||
          trimmed.startsWith("{") ||
          trimmed.startsWith("[")
        ) {
          try {
            data = JSON.parse(trimmed) as T;
          } catch {
            data = null;
          }
        }
        if (!response.ok) {
          if (
            data &&
            typeof data === "object" &&
            "error" in data &&
            typeof (data as { error?: unknown }).error === "string"
          ) {
            errorMessage = (data as { error: string }).error;
          } else {
            errorMessage = `HTTP ${response.status} ${response.statusText || "Error"}`.trim();
          }
        }
      } else if (!response.ok) {
        errorMessage = `HTTP ${response.status} ${response.statusText || "Error"}`.trim();
      }
    }

    return { ok: response.ok, status: response.status, data, errorMessage };
  } catch (err) {
    const isTimeout = err instanceof DOMException && err.name === "TimeoutError";
    return {
      ok: false,
      status: 0,
      data: null,
      errorMessage: isTimeout
        ? "Request timed out. The model or server took too long to respond."
        : err instanceof Error
        ? err.message
        : "Network request failed",
    };
  } finally {
    if (timeoutId !== undefined && typeof window !== "undefined") {
      window.clearTimeout(timeoutId);
    }
    if (callerSignal && onCallerAbort) {
      callerSignal.removeEventListener("abort", onCallerAbort);
    }
  }
}

/**
 * Authenticated file download helper with global 401 session-expiry handling so
 * expired sessions redirect cleanly instead of saving a JSON error as a .csv file.
 */
export async function apiDownload(
  url: string,
  fallbackFilename: string
): Promise<{ ok: boolean; errorMessage: string }> {
  try {
    const response = await fetch(url, { credentials: "include" });
    if (response.status === 401 && unauthorizedListener) {
      unauthorizedListener();
      return { ok: false, errorMessage: "Authentication required" };
    }
    if (!response.ok) {
      const text = (await response.text()).trim();
      let msg = `HTTP ${response.status}`;
      try {
        const parsed = JSON.parse(text) as { error?: string };
        if (parsed.error) msg = parsed.error;
      } catch {
        if (text) msg = text.slice(0, 160);
      }
      return { ok: false, errorMessage: msg };
    }
    const blob = await response.blob();
    const objURL = URL.createObjectURL(blob);
    const a = document.createElement("a");
    a.href = objURL;
    a.download = fallbackFilename;
    document.body.appendChild(a);
    a.click();
    a.remove();
    URL.revokeObjectURL(objURL);
    return { ok: true, errorMessage: "" };
  } catch (err) {
    return {
      ok: false,
      errorMessage: err instanceof Error ? err.message : "Download failed",
    };
  }
}
