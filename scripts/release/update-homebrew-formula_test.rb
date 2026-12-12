# frozen_string_literal: true

require "minitest/autorun"
require "json"
require "fileutils"
require "open3"
require "rbconfig"
require "tmpdir"
require "yaml"

class UpdateHomebrewFormulaTest < Minitest::Test
  SCRIPT = File.expand_path("update-homebrew-formula.rb", __dir__)
  WORKFLOW = File.expand_path("../../.github/workflows/release.yml", __dir__)
  JOB = "homebrew-tap"
  FORMULA_PATH = "homebrew-tap/Formula/trvl.rb"
  TAP_PATH = "homebrew-tap"
  UPDATE_STEP = "Update Homebrew Formula"
  PUBLISH_STEP = "Publish Homebrew Formula"
  PLATFORMS = %w[darwin_amd64 darwin_arm64 linux_amd64 linux_arm64].freeze
  FIXTURE = <<~'FORMULA'
    class Trvl < Formula
      desc "Fixture metadata must survive"
      license "PolyForm-Noncommercial-1.0.0"
      # Retain this comment and the installation method.
      on_macos do
        on_intel do
          url "https://github.com/MikkoParkkola/trvl/releases/download/v1.20.0/trvl_1.20.0_darwin_amd64.tar.gz"
          sha256 "0000000000000000000000000000000000000000000000000000000000000000"
        end
        on_arm do
          url "https://github.com/MikkoParkkola/trvl/releases/download/v1.20.0/trvl_1.20.0_darwin_arm64.tar.gz"
          sha256 "0000000000000000000000000000000000000000000000000000000000000000"
        end
      end
      on_linux do
        on_intel do
          url "https://github.com/MikkoParkkola/trvl/releases/download/v1.20.0/trvl_1.20.0_linux_amd64.tar.gz"
          sha256 "0000000000000000000000000000000000000000000000000000000000000000"
        end
        on_arm do
          url "https://github.com/MikkoParkkola/trvl/releases/download/v1.20.0/trvl_1.20.0_linux_arm64.tar.gz"
          sha256 "0000000000000000000000000000000000000000000000000000000000000000"
        end
      end
      def install
        bin.install "trvl"
      end
    end
  FORMULA

  # HBT12.UPDATE.1: these inputs do not change when the shipped formula changes.
  def test_normalizes_existing_explicit_version
    input = with_version('  version "1.20.0"')
    assert_includes input, '  version "1.20.0"'
    assert_update(input)
  end

  def test_preserves_url_derived_version
    refute_match(/^[[:space:]]*version[[:space:]]+/, FIXTURE)
    assert_update(FIXTURE)
  end

  # HBT12.UPDATE.2: each input breaks one condition, after three valid platforms.
  def test_missing_fourth_checksum_preserves_every_original_byte
    assert_rejected(FIXTURE, checksums.lines.take(3).join,
                    "missing checksum for trvl_1.21.0_linux_arm64.tar.gz")
  end

  def test_unmatched_fourth_url_preserves_every_original_byte
    input = FIXTURE.sub("1.20.0_linux_arm64.tar.gz", "1.20.0_linux_riscv64.tar.gz")
    assert_rejected(input, checksums, "failed to update linux_arm64 block")
  end

  def test_duplicate_version_preserves_every_original_byte
    input = with_version("  version \"1.20.0\"\n  version \"1.19.0\"")
    assert_includes input, "  version \"1.20.0\"\n  version \"1.19.0\"\n"
    assert_rejected(input, checksums, "multiple version declarations")
  end

  def test_unsupported_version_preserves_every_original_byte
    input = with_version("  version '1.20.0'")
    assert_includes input, "  version '1.20.0'\n"
    assert_rejected(input, checksums, "unsupported version declaration")
  end

  # A parenthesized call is the same declaration without the whitespace the
  # detectors keyed on; it must be seen and then refused, not silently kept.
  def test_parenthesized_version_preserves_every_original_byte
    input = with_version('  version("1.20.0")')
    assert_includes input, "  version(\"1.20.0\")\n"
    assert_rejected(input, checksums, "unsupported version declaration")
  end

  # HBT12.GUARD.3: run the live YAML body without first repairing its input.
  def test_actual_validation_accepts_a_valid_formula
    out, err, status = run_validation(FIXTURE)
    assert status.success?, out + err
  end

  def test_actual_validation_rejects_version_even_before_a_successful_command
    _out, err, status = run_validation(with_version('  version "1.20.0"'))
    refute status.success?
    assert_includes err, "explicit version"
  end

  def test_actual_validation_rejects_wrong_fourth_release_url
    input = FIXTURE.sub("/v1.20.0/trvl_1.20.0_linux_arm64", "/v1.19.0/trvl_1.19.0_linux_arm64")
    _out, _err, status = run_validation(input)
    refute status.success?
  end

  # A count of four tag-versioned URLs is satisfied by a duplicate; only a
  # per-platform assertion notices that linux_arm64 went missing.
  def test_actual_validation_rejects_a_duplicated_platform_url
    input = FIXTURE.sub("/v1.20.0/trvl_1.20.0_linux_arm64", "/v1.20.0/trvl_1.20.0_darwin_arm64")
    _out, err, status = run_validation(input)
    refute status.success?
    assert_includes err, "linux_arm64"
  end

  def test_actual_validation_rejects_a_single_quoted_version
    _out, err, status = run_validation(with_version("  version '1.20.0'"))
    refute status.success?
    assert_includes err, "explicit version"
  end

  def test_actual_validation_rejects_a_parenthesized_version
    _out, err, status = run_validation(with_version('  version("1.20.0")'))
    refute status.success?
    assert_includes err, "explicit version"
  end

  # Literal portability contract; behavior alone cannot distinguish grep dialects.
  def test_validation_uses_the_reviewed_portable_guard
    body = named_step(workflow_steps, "Validate Homebrew Formula").fetch("run")
    assert_includes body, "grep -Eq '^[[:space:]]*version[[:space:](]'"
  end

  def test_step_lookup_accepts_one_and_refuses_missing_or_duplicate_names
    step = { "name" => "Validate Homebrew Formula", "run" => "true\n" }
    assert_same step, named_step([step], "Validate Homebrew Formula")
    assert_raises(Minitest::Assertion) { named_step([], "Validate Homebrew Formula") }
    assert_raises(Minitest::Assertion) { named_step([step, step.dup], "Validate Homebrew Formula") }
  end

  def test_validation_precedes_success_gated_publication
    steps = workflow_steps
    update = named_step(steps, UPDATE_STEP)
    validate = named_step(steps, "Validate Homebrew Formula")
    publish = named_step(steps, PUBLISH_STEP)
    assert_operator steps.index(update), :<, steps.index(validate)
    assert_operator steps.index(validate), :<, steps.index(publish)
    [update, validate, publish].each do |step|
      refute step.key?("continue-on-error")
      refute_match(/(?:always|failure|cancelled)\s*\(/, step.fetch("if", ""))
      assert_equal "env.HAS_HOMEBREW_TAP_TOKEN == 'true'", step["if"]
    end
  end

  def test_update_derives_its_version_in_a_fresh_step_shell
    calls = assert_step_arguments(UPDATE_STEP, { "RELEASE_TAG" => "v1.21.0 candidate *" },
                          [["ruby", ["scripts/release/update-homebrew-formula.rb",
                                     "homebrew-tap/Formula/trvl.rb", "1.21.0 candidate *",
                                     "dist/checksums.txt"]]])
    assert_equal 1, calls.length, "Update must only invoke the updater"
  end

  def test_validate_derives_its_version_in_a_fresh_step_shell
    assert_step_arguments("Validate Homebrew Formula", { "RELEASE_TAG" => "v1.21.0 candidate *" },
                          [["ruby", ["-c", "homebrew-tap/Formula/trvl.rb"]]])
  end

  def test_publish_accepts_url_derived_formula_and_derives_commit_version
    calls = assert_step_arguments(PUBLISH_STEP, { "RELEASE_TAG" => "v1.21.0 candidate *" },
                          [["git", ["-C", "homebrew-tap", "commit", "-m",
                                    "Update trvl formula to v1.21.0 candidate *"]],
                           ["git", ["-C", "homebrew-tap", "push", "origin", "HEAD:main"]]])
    assert_empty calls.select { |call| %w[ruby gh grep].include?(call.first) },
                 "Publish must not perform Update or Validate again"
  end

  # MIK-11337: a missing token fails the run on the main repository, in a job of
  # its own so the sibling publish jobs still run.
  def test_tap_job_fails_loudly_without_the_token
    assert_empty tap_job_problems(load_workflow)
  end

  def test_tap_job_checker_rejects_each_broken_shape
    {
      "guard moved into the build job" => ->(wf) { wf["jobs"]["goreleaser"]["steps"].unshift(wf["jobs"][JOB]["steps"].shift) },
      "needs something other than goreleaser" => ->(wf) { wf["jobs"][JOB]["needs"] = "security-gate" },
      "continue-on-error on the job" => ->(wf) { wf["jobs"][JOB]["continue-on-error"] = true },
      "continue-on-error on the guard" => ->(wf) { guard_step(wf)["continue-on-error"] = true },
      "an OR condition" => ->(wf) { guard_step(wf)["if"] = guard_step(wf)["if"].sub("&&", "||") },
      "no exit" => ->(wf) { guard_step(wf)["run"] = guard_step(wf)["run"].sub("exit 1", "# exit 1") },
      "annotation to stderr" => ->(wf) { guard_step(wf)["run"] = guard_step(wf)["run"].sub(/"\n/, "\" >&2\n") },
      "guard after the tap checkout" => ->(wf) { wf["jobs"][JOB]["steps"].rotate!(1) },
      "a publisher waiting on the tap job" => ->(wf) { wf["jobs"]["docker"]["needs"] = ["security-gate", "goreleaser", JOB] },
      "an ungated tap step" => ->(wf) { named_step(wf["jobs"][JOB]["steps"], "Checkout Homebrew tap").delete("if") },
      "an ungated checksum download" => ->(wf) { named_step(wf["jobs"][JOB]["steps"], "Fetch build checksums").delete("if") }
    }.each do |label, mutate|
      wf = Marshal.load(Marshal.dump(load_workflow))
      mutate.call(wf)
      refute_empty tap_job_problems(wf), "the checker accepted: #{label}"
    end
  end

  # A re-run for an older release must not replace a newer formula; an equal or
  # older tap is updated.
  def test_publish_leaves_a_newer_tap_alone
    tap_head, log = run_publish_against_tap("1.22.0")
    assert_equal 1, log, "a tap ahead of the release was changed"
    assert_equal "1.22.0", tap_head
  end

  def test_publish_updates_an_older_tap
    _tap_head, log = run_publish_against_tap("1.20.0")
    assert_equal 2, log, "an older tap was not updated"
  end

  private

  def load_workflow
    YAML.load_file(WORKFLOW)
  end

  def guard_step(workflow)
    named_step(workflow["jobs"][JOB]["steps"], "Require HOMEBREW_TAP_TOKEN")
  end

  TAP_GATE = "env.HAS_HOMEBREW_TAP_TOKEN == 'true'"
  GUARD_CONDITION = "github.repository == 'MikkoParkkola/trvl' && env.HAS_HOMEBREW_TAP_TOKEN != 'true'"

  # Everything wrong with the tap job's shape, as sentences; empty when it is right.
  def tap_job_problems(workflow)
    jobs = workflow.fetch("jobs")
    job = jobs[JOB]
    return ["no #{JOB} job"] unless job

    problems = []
    problems << "the job must need exactly goreleaser" unless job["needs"] == "goreleaser"
    problems << "the job has continue-on-error" if job.key?("continue-on-error")
    jobs.each do |name, other|
      needs = Array(other["needs"])
      problems << "#{name} waits on the tap job" if name != JOB && needs.include?(JOB)
    end
    steps = job.fetch("steps")
    guards = steps.select { |s| s["name"] == "Require HOMEBREW_TAP_TOKEN" }
    problems << "need exactly one guard step in the job" unless guards.length == 1
    problems << "the guard must be the first step" unless steps.first && steps.first["name"] == "Require HOMEBREW_TAP_TOKEN"
    guard = guards.first
    if guard
      problems << "the guard has continue-on-error" if guard.key?("continue-on-error")
      problems << "the guard condition must be #{GUARD_CONDITION}" unless guard["if"] == GUARD_CONDITION
      lines = guard.fetch("run", "").lines.map(&:strip).reject { |l| l.start_with?("#") }
      problems << "the guard needs an active exit 1" unless lines.include?("exit 1")
      annotation = lines.find { |l| l.include?("::error") && l.include?("HOMEBREW_TAP_TOKEN") }
      problems << "the guard needs an ::error naming the secret" unless annotation
      problems << "the annotation must go to stdout" if annotation&.include?(">&2")
    end
    steps.each do |step|
      next if step.equal?(guard)
      problems << "#{step['name']} must be gated on the token" unless step["if"].to_s.start_with?(TAP_GATE)
    end
    problems << "no step may run before the guard" if guard && steps.index(guard) != 0
    problems
  end

  # Build a tap whose committed formula is at tap_version, leave the working copy
  # rewritten for release 1.21.0 as the updater would, run the real Publish step
  # body with real git, and return [committed version, commit count].
  def run_publish_against_tap(tap_version)
    body = named_step(workflow_steps, PUBLISH_STEP).fetch("run")
    Dir.mktmpdir("homebrew-ahead-test-") do |dir|
      tap = File.join(dir, TAP_PATH)
      formula = File.join(tap, "Formula", "trvl.rb")
      FileUtils.mkdir_p(File.dirname(formula))
      git_env = ENV.keys.grep(/^GIT_/).map { |key| [key, nil] }.to_h
      git_env.merge!("GIT_CONFIG_GLOBAL" => File::NULL, "GIT_CONFIG_SYSTEM" => File::NULL,
                     "GIT_AUTHOR_NAME" => "t", "GIT_AUTHOR_EMAIL" => "t@example.invalid",
                     "GIT_COMMITTER_NAME" => "t", "GIT_COMMITTER_EMAIL" => "t@example.invalid")
      run = ->(*cmd) { Open3.capture3(git_env, *cmd) }
      File.write(formula, FIXTURE.gsub("1.20.0", tap_version))
      run.call("git", "-C", tap, "init", "-q")
      run.call("git", "-C", tap, "add", "Formula/trvl.rb")
      _o, err, st = run.call("git", "-C", tap, "commit", "-q", "-m", "seed")
      assert st.success?, err
      File.write(formula, FIXTURE.gsub("1.20.0", "1.21.0"))
      script = File.join(dir, "publish.sh")
      File.write(script, body)
      # The push has no remote to reach; what matters is whether a commit was made.
      Open3.capture3(git_env.merge("RELEASE_TAG" => "v1.21.0"),
                     "/bin/bash", "--noprofile", "--norc", "-e", script, chdir: dir)
      count, = run.call("git", "-C", tap, "rev-list", "--count", "HEAD")
      shown, = run.call("git", "-C", tap, "show", "HEAD:Formula/trvl.rb")
      head_version = shown[%r{/download/v(\d+\.\d+\.\d+)/}, 1]
      [head_version, count.to_i]
    end
  end

  def with_version(line)
    FIXTURE.sub('  license "PolyForm-Noncommercial-1.0.0"' + "\n",
                '  license "PolyForm-Noncommercial-1.0.0"' + "\n" + line + "\n")
  end

  def checksums
    PLATFORMS.each_with_index.map do |platform, index|
      "#{(index + 1).to_s * 64}  trvl_1.21.0_#{platform}.tar.gz"
    end.join("\n") + "\n"
  end

  def with_files(input, hashes)
    Dir.mktmpdir("homebrew-contract-test-") do |dir|
      formula = File.join(dir, "trvl.rb")
      sums = File.join(dir, "checksums.txt")
      File.write(formula, input)
      File.write(sums, hashes)
      yield formula, sums
    end
  end

  def assert_update(input)
    with_files(input, checksums) do |formula, sums|
      _out, err, status = Open3.capture3(RbConfig.ruby, SCRIPT, formula, "1.21.0", sums)
      assert status.success?, err
      actual = File.read(formula)
      expected = FIXTURE.dup
      PLATFORMS.each_with_index do |platform, index|
        old_pair = %Q(url "https://github.com/MikkoParkkola/trvl/releases/download/v1.20.0/trvl_1.20.0_#{platform}.tar.gz"\n      sha256 "#{'0' * 64}")
        new_pair = %Q(url "https://github.com/MikkoParkkola/trvl/releases/download/v1.21.0/trvl_1.21.0_#{platform}.tar.gz"\n      sha256 "#{(index + 1).to_s * 64}")
        assert_includes expected, old_pair
        expected.sub!(old_pair, new_pair)
        assert_includes actual, new_pair
      end
      assert_equal expected, actual
    end
  end

  def assert_rejected(input, hashes, diagnostic)
    with_files(input, hashes) do |formula, sums|
      _out, err, status = Open3.capture3(RbConfig.ruby, SCRIPT, formula, "1.21.0", sums)
      assert_equal 1, status.exitstatus
      assert_includes err, diagnostic
      assert_equal input, File.binread(formula)
    end
  end

  def workflow_steps
    YAML.load_file(WORKFLOW).fetch("jobs").fetch(JOB).fetch("steps")
  end

  def named_step(steps, name)
    matches = steps.select { |step| step["name"] == name }
    assert_equal 1, matches.length, "expected exactly one #{name} step"
    matches.first
  end

  def assert_step_arguments(name, environment, expected_calls)
    body = named_step(workflow_steps, name).fetch("run")
    refute_empty body.strip
    Dir.mktmpdir("homebrew-argv-test-") do |dir|
      bin = File.join(dir, "recorders")
      FileUtils.mkdir_p(bin)
      formula = File.join(dir, FORMULA_PATH)
      FileUtils.mkdir_p(File.dirname(formula))
      File.write(formula, FIXTURE.gsub("1.20.0", "1.21.0 candidate *"))
      File.write(File.join(dir, "wildcard-sentinel"), "not a version argument")
      log = File.join(dir, "arguments.jsonl")
      recorder = "#!#{RbConfig.ruby}\n" + <<~'RUBY'
        require "json"
        name = File.basename($PROGRAM_NAME)
        File.open(ENV.fetch("ARGUMENT_LOG"), "a") { |file| file.puts(JSON.generate([name, ARGV])) }
        exec "/usr/bin/grep", *ARGV if name == "grep"
        exit 1 if name == "git" && ARGV.include?("diff") && ARGV.include?("--quiet")
      RUBY
      %w[git gh ruby grep].each do |command|
        path = File.join(bin, command)
        File.write(path, recorder)
        File.chmod(0o755, path)
      end
      shell = File.join(dir, "step.sh")
      File.write(shell, body)
      env = ENV.keys.grep(/^GIT_/).map { |key| [key, nil] }.to_h
      env.merge!("PATH" => "#{bin}:#{ENV.fetch('PATH')}", "ARGUMENT_LOG" => log,
                 "VERSION" => nil, "RELEASE_TAG" => nil)
      out, err, status = Open3.capture3(env.merge(environment),
                                      "/bin/bash", "--noprofile", "--norc", "-ex", shell, chdir: dir)
      assert status.success?, "#{name}: #{out}#{err}"
      assert File.file?(log), "#{name} must call its command boundary"
      calls = File.readlines(log).map { |line| JSON.parse(line) }
      expected_calls.each { |call| assert_equal 1, calls.count(call), "#{name}: #{calls.inspect}" }
      calls
    end
  end

  def run_validation(input)
    body = named_step(workflow_steps, "Validate Homebrew Formula").fetch("run")
    refute_empty body.strip
    Dir.mktmpdir("homebrew-workflow-test-") do |dir|
      formula = File.join(dir, FORMULA_PATH)
      FileUtils.mkdir_p(File.dirname(formula))
      File.write(formula, FIXTURE)
      git_env = ENV.keys.grep(/^GIT_/).map { |key| [key, nil] }.to_h
      git_env.merge!("GIT_CONFIG_GLOBAL" => File::NULL, "GIT_CONFIG_SYSTEM" => File::NULL)
      _out, err, status = Open3.capture3(git_env, "git", "init", "-q", File.join(dir, TAP_PATH))
      assert status.success?, err
      _out, err, status = Open3.capture3(git_env, "git", "-C", File.join(dir, TAP_PATH),
                                       "add", "Formula/trvl.rb")
      assert status.success?, err
      File.write(formula, input)
      shell = File.join(dir, "validate.sh")
      File.write(shell, body + "\ntrue\n")
      # Unlike tap env wiring, every producer step must derive VERSION itself.
      result = Open3.capture3(git_env.merge("VERSION" => nil, "RELEASE_TAG" => "v1.20.0"),
                             "/bin/bash", "--noprofile", "--norc", "-e", shell, chdir: dir)
      assert_equal input, File.binread(formula), "validation must not repair its fixture"
      result
    end
  end
end
