# Homebrew formula for Tapis (HEAD-only until the first versioned SemVer release tag).
# Once a tagged release is published, add pinned release archive `url` + `sha256` stanzas
# pointing to the prebuilt static binaries on GitHub Releases.
class Tapis < Formula
  desc "Open-source document-to-database sync engine with deterministic validation and visual HITL review"
  homepage "https://tapis.dev"
  license "Apache-2.0"
  head "https://github.com/tapis-dev/tapis.git", branch: "main"

  depends_on "go" => :build
  depends_on "node" => :build
  depends_on "pnpm" => :build

  def install
    cd "web" do
      system "pnpm", "install", "--frozen-lockfile"
      system "pnpm", "build"
    end
    cp_r Dir["web/dist/*"], "internal/webui/dist/"
    ENV["CGO_ENABLED"] = "0"
    ldflags = "-s -w -X main.version=#{version}"
    system "go", "build", "-trimpath", *std_go_args(ldflags: ldflags), "./cmd/tapis"
  end

  def caveats
    <<~EOS
      For scanned PDF rasterization with OpenAI-compatible or local Ollama vision models,
      install poppler:
        brew install poppler
    EOS
  end

  test do
    assert_match "tapis", shell_output("#{bin}/tapis version")
  end
end
