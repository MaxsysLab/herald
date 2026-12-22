# Changelog

All notable changes to Herald are recorded here. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and the project uses
[Semantic Versioning](https://semver.org/).

## [Unreleased]

The code reports its version as `0.1.0-dev`. Nothing has been tagged yet. This section
becomes `0.1.0` at the first release.

### Added

- The answer pipeline: input screen, deterministic lookup of exact facts (prices,
  hours, policies), retrieval from a knowledge base with a grounding threshold, an
  optional LLM draft held to the retrieved passages, and escalation to a human when an
  answer cannot be supported.
- The HTTP server: `POST /api/chat`, `GET /api/greeting`, an embeddable chat widget
  (`/widget.js`), a standalone test page (`/widget`), a management console (`/admin`)
  for editing the configuration, adding knowledge and testing the chat, and `/healthz`.
- One JSON configuration file per business, reloaded when saved from the console.
- LLM providers behind one interface: Groq (default), OpenAI, Grok, Ollama, or any
  OpenAI-compatible endpoint.
- Embedders: an offline stand-in for tests and demos, and hosted OpenAI or Voyage.
- An offline demo (`herald demo`) that needs no API keys.
- Design document: the v1 design.

### Project

- Stated who stands behind the project: published by Maxsys International
  Incorporated through MaxsysLab, built and contributed by CSEAM Technology
  Corporation.
- Added the community files: code of conduct, security policy, support, governance,
  maintainers, issue and pull request templates, code owners.
- Added documentation: quick start, configuration reference, deployment, security
  model, data handling, open questions.
- Added checks that run on every pull request: build and test, sign-off (DCO),
  licence metadata (REUSE), dependency review, secret scan, pinned actions, and the
  OpenSSF Scorecard.

### Fixed

- A configuration file that cannot be read is no longer replaced by the sample. Herald
  stops and names the file and the problem. A byte order mark is accepted.
- The default Groq model is now `openai/gpt-oss-120b`; Groq has retired the earlier
  one for free and developer accounts.
- When the model call fails, or comes back empty or cut off, Herald hands the question
  to a person and logs why, instead of answering with an error.
- A greeting is answered with a greeting.
- Service names and aliases match whole words only: "cap" no longer matches "capacity".
- When two service names fit a question, the longer one wins, and "pastries" finds
  "Pastry".
- With the offline embedder, a passage that shares no word with the question is no
  longer used because two words happened to hash alike.
- The console's write routes accept only JSON sent from the console's own page, so
  another web page cannot change the configuration. The console page itself is served
  only under `localhost`, an IP address, the name given to `-addr` or a name in
  `HERALD_CONSOLE_HOSTS`, so a domain pointed at the machine cannot read it.
- The console says when a change could not be written to the configuration file, and
  leaves things as they were, instead of reporting it saved.
- A save that fails part way, on a full disk for example, no longer damages the
  configuration file.
- A change that cannot be indexed or saved leaves the running officer and the
  configuration exactly as they were.
- The quick start saves your configuration and needs no `make`. It also says that
  OpenAI and Grok need the provider set as well as the key.
- Dependabot checks the Go modules and the pinned actions monthly.

### Known limits

- The management console and its write routes have no sign-in.
- The chat API accepts requests from any origin and has no rate limit.
- The knowledge index is held in memory and rebuilt at start.

See [docs/SECURITY-MODEL.md](docs/SECURITY-MODEL.md).
