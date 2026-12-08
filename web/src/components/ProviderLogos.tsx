import { Cpu, Sparkles } from "lucide-react";

interface LogoProps {
  size?: number;
}

export function GeminiMark({ size = 16 }: LogoProps) {
  return (
    <svg width={size} height={size} viewBox="0 0 24 24" fill="none" aria-hidden="true">
      <path
        d="M12 2C12 7.523 7.523 12 2 12c5.523 0 10 4.477 10 10 0-5.523 4.477-10 10-10-5.523 0-10-4.477-10-10Z"
        fill="#1A73E8"
      />
    </svg>
  );
}

export function AnthropicMark({ size = 16 }: LogoProps) {
  return (
    <svg width={size} height={size} viewBox="0 0 24 24" fill="none" aria-hidden="true">
      <path d="M13.6 4h3.2L22 20h-3.2l-1.1-3.6h-4.6L12 20H8.8L13.6 4Zm.4 9.7h2.8l-1.4-4.7-1.4 4.7ZM7.2 4h3L5.2 20H2L7.2 4Z" fill="#D97757" />
    </svg>
  );
}

export function OpenAIMark({ size = 16 }: LogoProps) {
  return (
    <svg width={size} height={size} viewBox="0 0 24 24" fill="none" aria-hidden="true">
      <circle cx="12" cy="12" r="9" stroke="currentColor" strokeWidth="2.2" />
      <path d="M12 6.5v11M7.2 9.25l9.6 5.5M16.8 9.25l-9.6 5.5" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" />
    </svg>
  );
}

export function ProviderLogo({ provider, size = 16 }: { provider: string; size?: number }) {
  switch (provider.toLowerCase()) {
    case "gemini":
      return <GeminiMark size={size} />;
    case "anthropic":
      return <AnthropicMark size={size} />;
    case "openai":
    case "azure":
    case "openai_compat":
      return <OpenAIMark size={size} />;
    case "ollama":
    case "lmstudio":
    case "vllm":
    case "llamacpp":
      return <Cpu size={size} aria-hidden="true" />;
    default:
      return <Sparkles size={size} aria-hidden="true" />;
  }
}
