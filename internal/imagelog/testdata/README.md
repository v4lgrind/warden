# itzg image facts (recorded 2026-12-04)

Recorded by `internal/servers/image_integration_test.go` (`-tags integration`,
`WARDEN_RECORD_IMAGE_LOGS=1`) on `itzg/minecraft-server:java25`
(sha256:d924139adbd5…, built 2026-11-30), Fabric 26.3.

- A jar copied by hand into `mods/` survives when `MODRINTH_PROJECTS` changes or is emptied.
- An emptied `MODRINTH_PROJECTS=""` removes what the image had downloaded (lithium gone).
- `MODRINTH_DOWNLOAD_DEPENDENCIES=required` downloads required dependencies (chunky → fabric-api).
- Modrinth project without a version for the loader/Minecraft version: the container exits with code 2 before Minecraft starts (`no_compatible_version.log`: "No files are available for the project 'Phosphor' for loader fabric and Minecraft version 26.3").
- Unknown Modrinth project: exit code 2 (`unknown_project.log`: "Project(s) could not be located: [warden-does-not-exist-xyz]").
- `CURSEFORGE_FILES=<page link>` works without `CF_API_KEY` (key built into the image).
- `CURSEFORGE_FILES` does not resolve dependencies: Fabric itself refuses to start, exit code 1 (`cf_missing_dependency.log`: "Mod 'Chunky' (chunky) 1.5.66 requires version 0.150.0 or later of fabric-api, which is missing!").
- Image log lines carry ANSI colour codes: strip them before matching.
