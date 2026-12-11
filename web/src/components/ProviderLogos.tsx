import { Sparkles } from "lucide-react";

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
      <path
        d="M13.6 4h3.2L22 20h-3.2l-1.1-3.6h-4.6L12 20H8.8L13.6 4Zm.4 9.7h2.8l-1.4-4.7-1.4 4.7ZM7.2 4h3L5.2 20H2L7.2 4Z"
        fill="#D97757"
      />
    </svg>
  );
}

export function OpenAIMark({ size = 16 }: LogoProps) {
  return (
    <svg width={size} height={size} viewBox="0 0 24 24" fill="none" aria-hidden="true">
      <circle cx="12" cy="12" r="9" stroke="currentColor" strokeWidth="2.1" />
      <path
        d="M12 6.5v11M7.2 9.25l9.6 5.5M16.8 9.25l-9.6 5.5"
        stroke="currentColor"
        strokeWidth="1.8"
        strokeLinecap="round"
      />
    </svg>
  );
}

export function AzureMark({ size = 16 }: LogoProps) {
  return (
    <svg width={size} height={size} viewBox="0 0 24 24" fill="none" aria-hidden="true" style={{ flexShrink: 0 }}>
      <path d="M13.2 3.5L5.2 19h4.6l4.6-9.5-1.2-6Z" fill="#0078D4" />
      <path d="M13.8 4.8L19.8 19H9.5l5.4-2.8-2.3-4.6 1.2-6.8Z" fill="#0284C7" />
    </svg>
  );
}

export function OpenRouterMark({ size = 16 }: LogoProps) {
  return (
    <svg width={size} height={size} viewBox="0 0 24 24" fill="none" aria-hidden="true">
      <path
        d="M4 12h4.5c2.2 0 3.5-5 6.5-5H20M8.5 12c2.2 0 3.5 5 6.5 5H20"
        stroke="#6366F1"
        strokeWidth="2.2"
        strokeLinecap="round"
      />
      <path d="M17.5 4.5L20 7l-2.5 2.5M17.5 14.5L20 17l-2.5 2.5" stroke="#6366F1" strokeWidth="2.1" strokeLinecap="round" strokeLinejoin="round" />
      <circle cx="4.5" cy="12" r="2" fill="#6366F1" />
    </svg>
  );
}

export function MetaMark({ size = 16 }: LogoProps) {
  return (
    <svg width={size} height={size} viewBox="0 0 24 24" fill="none" aria-hidden="true">
      <path
        d="M6.8 16.5c-2.1 0-3.3-1.8-3.3-4.3 0-2.9 1.6-5.2 3.7-5.2 1.8 0 3.1 1.6 4.8 4.6 1.7-3 3-4.6 4.8-4.6 2.1 0 3.7 2.3 3.7 5.2 0 2.5-1.2 4.3-3.3 4.3-1.7 0-2.9-1.3-4.3-3.6l-.9-1.5-.9 1.5c-1.4 2.3-2.6 3.6-4.3 3.6Z"
        stroke="#0081FB"
        strokeWidth="2.1"
        strokeLinecap="round"
        strokeLinejoin="round"
      />
    </svg>
  );
}

export function MistralMark({ size = 16 }: LogoProps) {
  return (
    <svg width={size} height={size} viewBox="0 0 24 24" fill="none" aria-hidden="true" style={{ flexShrink: 0 }}>
      <rect x="3" y="4" width="4" height="3.5" fill="#D97706" />
      <rect x="17" y="4" width="4" height="3.5" fill="#D97706" />
      <rect x="3" y="7.5" width="7.5" height="3.5" fill="#EA580C" />
      <rect x="13.5" y="7.5" width="7.5" height="3.5" fill="#EA580C" />
      <rect x="3" y="11" width="18" height="3.5" fill="#DC2626" />
      <rect x="3" y="14.5" width="4" height="3.5" fill="#B91C1C" />
      <rect x="10" y="14.5" width="4" height="3.5" fill="#B91C1C" />
      <rect x="17" y="14.5" width="4" height="3.5" fill="#B91C1C" />
      <rect x="3" y="18" width="6.5" height="3" fill="#991B1B" />
      <rect x="14.5" y="18" width="6.5" height="3" fill="#991B1B" />
    </svg>
  );
}

export function DashScopeMark({ size = 16 }: LogoProps) {
  return (
    <svg width={size} height={size} viewBox="0 0 24 24" fill="none" aria-hidden="true">
      <path
        d="M12 2.5L19.8 7v9l-7.8 4.5L4.2 16V7L12 2.5Z"
        stroke="#615CED"
        strokeWidth="2.1"
        strokeLinejoin="round"
      />
      <path d="M12 6.8L16 9.1v4.8L12 16.2 8 13.9V9.1L12 6.8Z" fill="#615CED" />
    </svg>
  );
}

export function ZhipuMark({ size = 16 }: LogoProps) {
  return (
    <svg width={size} height={size} viewBox="0 0 24 24" fill="none" aria-hidden="true">
      <rect x="3" y="3" width="18" height="18" rx="4.5" fill="#3859FF" />
      <path
        d="M7.5 8h9L8 16h8.5"
        stroke="#FFFFFF"
        strokeWidth="2.3"
        strokeLinecap="round"
        strokeLinejoin="round"
      />
    </svg>
  );
}

export function MoonshotMark({ size = 16 }: LogoProps) {
  return (
    <svg width={size} height={size} viewBox="0 0 24 24" fill="none" aria-hidden="true" style={{ flexShrink: 0 }}>
      <path
        d="M15.8 4.6a7.8 7.8 0 1 0 3.6 13.9 6.6 6.6 0 0 1-8.7-9.1 6.7 6.7 0 0 1 5.1-4.8Z"
        fill="#0284C7"
      />
      <circle cx="17.8" cy="7.2" r="2.1" fill="#0369A1" />
    </svg>
  );
}

export function VolcengineMark({ size = 16 }: LogoProps) {
  return (
    <svg width={size} height={size} viewBox="0 0 24 24" fill="none" aria-hidden="true" style={{ flexShrink: 0 }}>
      <path d="M3.5 18.5L10.5 5.5l4.2 7.5-3.2 5.5H3.5Z" fill="#1664FF" />
      <path d="M11.5 18.5l4.5-8 4.5 8h-9Z" fill="#0284C7" />
    </svg>
  );
}

export function MiniMaxMark({ size = 16 }: LogoProps) {
  return (
    <svg width={size} height={size} viewBox="0 0 24 24" fill="none" aria-hidden="true" style={{ flexShrink: 0 }}>
      <path
        d="M3.5 16.5V8.5l4.2 5.2L12 8.5l4.3 5.2 4.2-5.2v8"
        stroke="#E11D48"
        strokeWidth="2.3"
        strokeLinecap="round"
        strokeLinejoin="round"
      />
      <circle cx="12" cy="5.2" r="1.8" fill="#BE123C" />
    </svg>
  );
}

export function CohereMark({ size = 16 }: LogoProps) {
  return (
    <svg width={size} height={size} viewBox="0 0 24 24" fill="none" aria-hidden="true" style={{ flexShrink: 0 }}>
      <rect x="3.5" y="5" width="11.5" height="6.2" rx="3.1" fill="#2F6F5E" />
      <rect x="9" y="12.8" width="11.5" height="6.2" rx="3.1" fill="#9333EA" />
      <circle cx="18.2" cy="8.1" r="2.6" fill="#DC2626" />
    </svg>
  );
}

export function HuggingFaceMark({ size = 16 }: LogoProps) {
  return (
    <svg width={size} height={size} viewBox="0 0 24 24" fill="none" aria-hidden="true" style={{ flexShrink: 0 }}>
      <circle cx="12" cy="12" r="8.8" fill="#F59E0B" stroke="#18181B" strokeWidth="1.9" />
      <circle cx="9.2" cy="10.2" r="1.35" fill="#18181B" />
      <circle cx="14.8" cy="10.2" r="1.35" fill="#18181B" />
      <path d="M8.5 14c1 1.6 2.2 2.2 3.5 2.2s2.5-.6 3.5-2.2" stroke="#18181B" strokeWidth="1.8" strokeLinecap="round" />
    </svg>
  );
}

export function DeepSeekMark({ size = 16 }: LogoProps) {
  return (
    <svg width={size} height={size} viewBox="0 0 24 24" fill="none" aria-hidden="true">
      <path
        d="M3.5 13.5c0-4.2 3.8-7.5 8.5-7.5 3.6 0 6.5 1.8 7.8 4.7l1.7-1.4c-.2 2.4-1.3 4.3-2.9 5.5-1.4 2.1-3.9 3.2-7.1 3.2-4.6 0-8-2-8-4.5Z"
        fill="#4D6BFE"
      />
      <circle cx="9.2" cy="11.8" r="1.2" fill="#FFFFFF" />
    </svg>
  );
}

export function XAIMark({ size = 16 }: LogoProps) {
  return (
    <svg width={size} height={size} viewBox="0 0 24 24" fill="none" aria-hidden="true">
      <path d="M5 19L19 5" stroke="currentColor" strokeWidth="2.4" strokeLinecap="round" />
      <path d="M7.2 7.2l4.1 4.1M12.8 12.8l4 6.2" stroke="currentColor" strokeWidth="2.2" strokeLinecap="round" />
      <circle cx="12" cy="12" r="8.8" stroke="currentColor" strokeWidth="1.6" strokeDasharray="36 16" />
    </svg>
  );
}

export function GroqMark({ size = 16 }: LogoProps) {
  return (
    <svg width={size} height={size} viewBox="0 0 24 24" fill="none" aria-hidden="true">
      <path
        d="M17.8 8.3A7.5 7.5 0 1 0 19.5 13h-7.2"
        stroke="#F55036"
        strokeWidth="2.5"
        strokeLinecap="round"
        strokeLinejoin="round"
      />
      <circle cx="12.3" cy="13" r="1.7" fill="#F55036" />
    </svg>
  );
}

export function TogetherMark({ size = 16 }: LogoProps) {
  return (
    <svg width={size} height={size} viewBox="0 0 24 24" fill="none" aria-hidden="true" style={{ flexShrink: 0 }}>
      <circle cx="9" cy="12" r="5.2" stroke="#0F6FFF" strokeWidth="2.2" />
      <circle cx="15" cy="12" r="5.2" stroke="#0284C7" strokeWidth="2.2" />
    </svg>
  );
}

export function FireworksMark({ size = 16 }: LogoProps) {
  return (
    <svg width={size} height={size} viewBox="0 0 24 24" fill="none" aria-hidden="true">
      <path
        d="M12 3v5M12 16v5M3 12h5M16 12h5M5.6 5.6l3.5 3.5M14.9 14.9l3.5 3.5M18.4 5.6l-3.5 3.5M9.1 14.9l-3.5 3.5"
        stroke="#7C3AED"
        strokeWidth="2.2"
        strokeLinecap="round"
      />
      <circle cx="12" cy="12" r="2.2" fill="#A855F7" />
    </svg>
  );
}

export function SiliconFlowMark({ size = 16 }: LogoProps) {
  return (
    <svg width={size} height={size} viewBox="0 0 24 24" fill="none" aria-hidden="true">
      <path
        d="M17 6.5c-1.4-1.2-3.3-1.8-5.2-1.5-2.6.4-4.3 2.1-4.3 4 0 2.2 2 3.1 4.8 3.6 2.8.5 4.7 1.4 4.7 3.6 0 2-1.8 3.6-4.5 3.8-2 .2-4-.4-5.5-1.6"
        stroke="#6D28D9"
        strokeWidth="2.4"
        strokeLinecap="round"
      />
    </svg>
  );
}

export function NvidiaMark({ size = 16 }: LogoProps) {
  return (
    <svg width={size} height={size} viewBox="0 0 24 24" fill="none" aria-hidden="true" style={{ flexShrink: 0 }}>
      <path
        d="M2.8 12.2C5.2 7.8 9 6 13.2 6c4.2 0 7.1 2.3 8 6-1.5 3.8-4.7 6-9 6-3.7 0-6.8-1.9-9.4-5.8Z"
        stroke="#4D8B00"
        strokeWidth="2.1"
        strokeLinejoin="round"
      />
      <path
        d="M8.5 12.2c1-1.9 2.7-2.8 4.8-2.6 1.8.2 3.2 1.3 3.7 2.8-.9 1.6-2.4 2.5-4.4 2.5-1.6 0-3-.9-4.1-2.7Z"
        fill="#4D8B00"
      />
    </svg>
  );
}

export function OllamaMark({ size = 16 }: LogoProps) {
  return (
    <svg width={size} height={size} viewBox="0 0 24 24" fill="none" aria-hidden="true" style={{ flexShrink: 0 }}>
      <path
        d="M8 9.2V5.5c0-1 .8-1.5 1.5-1.5s1.5.7 1.5 1.8v2.4h2V5.8c0-1.1.8-1.8 1.5-1.8S16 4.5 16 5.5v3.7a5.6 5.6 0 0 1 2 4.3c0 3.4-2.7 6-6 6s-6-2.6-6-6a5.6 5.6 0 0 1 2-4.3Z"
        stroke="currentColor"
        strokeWidth="2"
        strokeLinejoin="round"
      />
      <circle cx="9.8" cy="12.5" r="1.35" fill="currentColor" />
      <circle cx="14.2" cy="12.5" r="1.35" fill="currentColor" />
      <path d="M10.6 15.4c.8.6 2 .6 2.8 0" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" />
    </svg>
  );
}

export function LMStudioMark({ size = 16 }: LogoProps) {
  return (
    <svg width={size} height={size} viewBox="0 0 24 24" fill="none" aria-hidden="true" style={{ flexShrink: 0 }}>
      <rect x="3" y="4" width="18" height="16" rx="3.5" fill="#4338CA" />
      <path
        d="M7.2 8.8v6.4h3.2M12.8 15.2V8.8l2.2 3.3 2.2-3.3v6.4"
        stroke="#FFFFFF"
        strokeWidth="2.1"
        strokeLinecap="round"
        strokeLinejoin="round"
      />
    </svg>
  );
}

export function VLLMMark({ size = 16 }: LogoProps) {
  return (
    <svg width={size} height={size} viewBox="0 0 24 24" fill="none" aria-hidden="true" style={{ flexShrink: 0 }}>
      <path d="M4.5 5.5L11.2 19l2.2-4.5L9.2 5.5H4.5Z" fill="#0284C7" />
      <path d="M13.5 5.5L11.2 11h4l-3.8 8L19.5 9.2h-4l2.8-3.7h-4.8Z" fill="#D97706" />
    </svg>
  );
}

export function LlamaCppMark({ size = 16 }: LogoProps) {
  return (
    <svg width={size} height={size} viewBox="0 0 24 24" fill="none" aria-hidden="true" style={{ flexShrink: 0 }}>
      <rect x="3.5" y="4" width="17" height="16" rx="3.5" stroke="#0F766E" strokeWidth="2.1" />
      <path d="M7.2 12h4.2M9.3 9.9v4.2M13.2 12h4.2M15.3 9.9v4.2" stroke="#0F766E" strokeWidth="2.1" strokeLinecap="round" />
    </svg>
  );
}

export function LiteLLMMark({ size = 16 }: LogoProps) {
  return (
    <svg width={size} height={size} viewBox="0 0 24 24" fill="none" aria-hidden="true" style={{ flexShrink: 0 }}>
      <path d="M4 17.5h16" stroke="#C2410C" strokeWidth="2.2" strokeLinecap="round" />
      <path d="M6 17.5V12a6 6 0 0 1 12 0v5.5" stroke="#C2410C" strokeWidth="2.2" strokeLinecap="round" />
      <path d="M12 6v11.5" stroke="#EA580C" strokeWidth="2.1" strokeLinecap="round" />
      <circle cx="12" cy="5.5" r="2.1" fill="#C2410C" />
    </svg>
  );
}

export function CustomCompatMark({ size = 16 }: LogoProps) {
  return (
    <svg width={size} height={size} viewBox="0 0 24 24" fill="none" aria-hidden="true" style={{ flexShrink: 0 }}>
      <path
        d="M8.5 7.5v3.5m7-3.5v3.5M6.5 11h11v1.5a5.5 5.5 0 0 1-11 0V11ZM12 18v3"
        stroke="currentColor"
        strokeWidth="2"
        strokeLinecap="round"
        strokeLinejoin="round"
      />
    </svg>
  );
}

export function DemoMark({ size = 16 }: LogoProps) {
  return (
    <svg width={size} height={size} viewBox="0 0 24 24" fill="none" aria-hidden="true" style={{ flexShrink: 0 }}>
      <path
        d="M12 2.8L19.5 6v5.8c0 4.6-3.2 8.2-7.5 9.4-4.3-1.2-7.5-4.8-7.5-9.4V6L12 2.8Z"
        fill="#0A120C"
      />
      <path
        d="M8.8 12.2l2.2 2.2 4.4-4.6"
        stroke="#52FF00"
        strokeWidth="2.4"
        strokeLinecap="round"
        strokeLinejoin="round"
      />
    </svg>
  );
}

const ALIAS_MAP: Record<string, string> = {
  google: "gemini",
  "google-gemini": "gemini",
  claude: "anthropic",
  "azure-openai": "azure",
  azure_openai: "azure",
  foundry: "azure",
  "meta-ai": "meta",
  meta_ai: "meta",
  muse: "meta",
  qwen: "dashscope",
  alibaba: "dashscope",
  aliyun: "dashscope",
  glm: "zhipu",
  zai: "zhipu",
  kimi: "moonshot",
  doubao: "volcengine",
  ark: "volcengine",
  byteplus: "volcengine",
  grok: "xai",
  hf: "huggingface",
  "hugging-face": "huggingface",
  nim: "nvidia",
  "lm-studio": "lmstudio",
  sglang: "vllm",
  "llama.cpp": "llamacpp",
  "llama-server": "llamacpp",
  custom: "openai_compat",
  "openai-compat": "openai_compat",
};

export function ProviderLogo({ provider, size = 16 }: { provider: string; size?: number }) {
  const raw = provider.trim().toLowerCase();
  const key = ALIAS_MAP[raw] ?? raw;
  switch (key) {
    case "gemini":
      return <GeminiMark size={size} />;
    case "anthropic":
      return <AnthropicMark size={size} />;
    case "openai":
      return <OpenAIMark size={size} />;
    case "azure":
      return <AzureMark size={size} />;
    case "openrouter":
      return <OpenRouterMark size={size} />;
    case "meta":
      return <MetaMark size={size} />;
    case "mistral":
      return <MistralMark size={size} />;
    case "dashscope":
      return <DashScopeMark size={size} />;
    case "zhipu":
      return <ZhipuMark size={size} />;
    case "moonshot":
      return <MoonshotMark size={size} />;
    case "volcengine":
      return <VolcengineMark size={size} />;
    case "minimax":
      return <MiniMaxMark size={size} />;
    case "cohere":
      return <CohereMark size={size} />;
    case "huggingface":
      return <HuggingFaceMark size={size} />;
    case "deepseek":
      return <DeepSeekMark size={size} />;
    case "xai":
      return <XAIMark size={size} />;
    case "groq":
      return <GroqMark size={size} />;
    case "together":
      return <TogetherMark size={size} />;
    case "fireworks":
      return <FireworksMark size={size} />;
    case "siliconflow":
      return <SiliconFlowMark size={size} />;
    case "nvidia":
      return <NvidiaMark size={size} />;
    case "ollama":
      return <OllamaMark size={size} />;
    case "lmstudio":
      return <LMStudioMark size={size} />;
    case "vllm":
      return <VLLMMark size={size} />;
    case "llamacpp":
      return <LlamaCppMark size={size} />;
    case "litellm":
      return <LiteLLMMark size={size} />;
    case "openai_compat":
      return <CustomCompatMark size={size} />;
    case "demo":
      return <DemoMark size={size} />;
    default:
      return <Sparkles size={size} aria-hidden="true" />;
  }
}
