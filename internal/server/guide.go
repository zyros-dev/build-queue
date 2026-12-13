package server

import "strings"

// Repo is where the tool is installed from.
const Repo = "github.com/zyros-dev/build-queue"

// Guide returns the Markdown instructions to send to a new user.
func Guide(owner, url, token string) string {
	return strings.NewReplacer("{owner}", owner, "{url}", url, "{token}", token, "{repo}", Repo, "~", "`").Replace(`# Build on {owner}'s machines

You have an account on a shared build queue. Builds you submit run on those
machines, not on yours, and reuse the caches from your earlier builds.

## 1. Install the tool

~~~bash
go install {repo}/cmd/bq@latest
~~~

## 2. Sign in

This token is yours. Do not share it or commit it.

~~~bash
bq login --server {url} --token {token}
~~~

## 3. Set up a project

Run this once in the project's folder. It writes ~.bq.json~, where you set the
container image and the command to run.

~~~bash
bq init
~~~

## 4. Build

This sends your current files, committed or not, waits for a turn, and prints
the output. It exits with the build's exit code.

~~~bash
bq build
~~~

Other commands: ~bq status~ shows the queue, ~bq logs <id>~ prints a build's
output, and ~bq cancel <id>~ stops one. The web page is at {url}.

## For your coding agent

Add this line to the project's agent instructions:

> Build and test with ~bq build~ instead of running the build locally.
`)
}
