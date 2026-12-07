class Tapis < Formula
  desc "Open-source document-to-database sync engine with deterministic validation and visual HITL review"
  homepage "https://tapis.dev"
  url "https://github.com/tapis-dev/tapis/archive/refs/heads/main.tar.gz"
  license "Apache-2.0"

  depends_on "go" => :build
  depends_on "node" => :build
  depends_on "pnpm" => :build

  def install
    cd "web" do
      system "pnpm", "install"
      system "pnpm", "build"
    end
    cp_r Dir["web/dist/*"], "internal/webui/dist/"
    ENV["CGO_ENABLED"] = "0"
    system "go", "build", *std_go_args(ldflags: "-s -w"), "./cmd/tapis"
  end

  test do
    assert_match "tapis", shell_output("#{bin}/tapis version")
  end
end
