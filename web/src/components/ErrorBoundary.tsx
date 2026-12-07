import { Component } from "react";
import type { ErrorInfo, ReactNode } from "react";

interface ErrorBoundaryProps {
  children: ReactNode;
}

interface ErrorBoundaryState {
  hasError: boolean;
  message: string;
}

export class ErrorBoundary extends Component<ErrorBoundaryProps, ErrorBoundaryState> {
  constructor(props: ErrorBoundaryProps) {
    super(props);
    this.state = { hasError: false, message: "" };
  }

  static getDerivedStateFromError(error: Error): ErrorBoundaryState {
    return {
      hasError: true,
      message: error?.message || "Unexpected rendering error in Tapis Workbench",
    };
  }

  componentDidCatch(error: Error, info: ErrorInfo) {
    console.error("Tapis ErrorBoundary caught:", error, info.componentStack);
  }

  render() {
    if (this.state.hasError) {
      return (
        <main className="auth-shell dot-canvas">
          <div className="auth-card" role="alert">
            <h1>Workbench Recovery</h1>
            <p>
              Tapis encountered an unexpected UI error. Your SQLite database and pipelines remain safe.
            </p>
            <pre
              className="mono"
              style={{
                margin: 0,
                padding: "0.75rem",
                borderRadius: "8px",
                background: "var(--surface-subtle)",
                fontSize: "0.78rem",
                overflowX: "auto",
              }}
            >
              {this.state.message}
            </pre>
            <button
              type="button"
              className="btn btn-neon"
              onClick={() => window.location.reload()}
            >
              Reload Workbench
            </button>
          </div>
        </main>
      );
    }
    return this.props.children;
  }
}
