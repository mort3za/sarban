# Sarban

## Build

- After every code change, run `./build.sh` without asking. It builds `build/Sarban.app`.
- Do not close the running app or open the development build, unless the user asks for it. The user works with the installed app in `/Applications`, and the development build moves the Claude hook to itself.
- When the user asks to try the development build: `pkill -x sarban`, wait until it is closed, then `open "build/Sarban.app"`. After the test, go back in the same way with `open /Applications/Sarban.app`.
- If the build fails, show the error and fix it before you report the change as done.

## Release

- "Push with a new build" means a new release: follow *Release* in `docs/development.md`.
- Never publish a release without `Sarban-macos.zip`. Make a draft, upload the file, check that it is there, and only then publish.
