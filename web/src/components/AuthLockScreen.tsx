import type { FormEvent, ReactNode } from "react";
import { Lock } from "lucide-react";
import { PasswordInput } from "./PasswordInput";
import type { UIStrings } from "../i18n";

interface AuthLockScreenProps {
  brandMark: ReactNode;
  multiUser: boolean;
  authUserId: string;
  authInputId: string;
  authUsernameInput: string;
  authInput: string;
  authError: string;
  authBusy: boolean;
  t: UIStrings["auth"];
  a11y: UIStrings["a11y"];
  onUsernameChange: (val: string) => void;
  onPasswordChange: (val: string) => void;
  onSubmit: (e: FormEvent) => void;
}

export function AuthLockScreen({
  brandMark,
  multiUser,
  authUserId,
  authInputId,
  authUsernameInput,
  authInput,
  authError,
  authBusy,
  t,
  a11y,
  onUsernameChange,
  onPasswordChange,
  onSubmit,
}: AuthLockScreenProps) {
  return (
    <main className="auth-shell dot-canvas">
      <form className="auth-card" onSubmit={onSubmit}>
        <div style={{ display: "flex", alignItems: "center", gap: "0.75rem" }}>
          {brandMark}
          <div>
            <h1>{t.title}</h1>
            <p>{t.subtitle}</p>
          </div>
        </div>
        {authError && (
          <div id={`${authInputId}-err`} role="alert" className="validation-banner">
            {authError}
          </div>
        )}
        {multiUser && (
          <div className="field-card">
            <label htmlFor={authUserId}>{t.usernameLabel}</label>
            <input
              id={authUserId}
              type="text"
              autoComplete="username"
              required
              aria-invalid={Boolean(authError) || undefined}
              aria-describedby={authError ? `${authInputId}-err` : undefined}
              placeholder="alice"
              value={authUsernameInput}
              onChange={(e) => onUsernameChange(e.target.value)}
            />
          </div>
        )}
        <div className="field-card">
          <label htmlFor={authInputId}>{multiUser ? t.passwordLabel : t.tokenLabel}</label>
          <PasswordInput
            id={authInputId}
            autoComplete="current-password"
            required
            aria-invalid={Boolean(authError) || undefined}
            aria-describedby={authError ? `${authInputId}-err` : undefined}
            showLabel={a11y.showSecret}
            hideLabel={a11y.hideSecret}
            placeholder={multiUser ? t.passwordLabel : t.tokenLabel}
            value={authInput}
            onValueChange={onPasswordChange}
          />
        </div>
        <button type="submit" className="btn btn-neon" disabled={authBusy}>
          <Lock size={14} aria-hidden="true" />
          {authBusy ? t.verifying : t.unlockBtn}
        </button>
      </form>
    </main>
  );
}
