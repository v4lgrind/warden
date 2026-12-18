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

Recorded 2026-12-04 by hand (`docker run`, `itzg/minecraft-server:java17`):

- `cf_file_missing_dependency.log`: `CURSEFORGE_FILES` Craftable Smithing Templates on Fabric 1.20.1. The mod downloads; Fabric then stops with "requires any version of fabric-api, which is missing!", exit code 1, after `logs/latest.log` was written.
- `cf_pack_missing_dependency.log`: `AUTO_CURSEFORGE` All of Fabric 5 (1.18.2). Same Fabric message, "requires version 10.0.2 or later of enchdesc".
- Both were reported in 2024 as "authors disallowed distribution"; both downloaded fine on this date, so no pack needing manual downloads was found.

`manual_download.log` is **not recorded**. It is rebuilt from mc-image-helper's source
(`CurseForgeInstaller.handleFileNeedingManualDownload`, `InstallCurseForgeCommand.buildTabularOutput`,
`TabularOutput`) and from the logs in itzg/docker-minecraft-server issues #2735 and #3150. The mod names come
from #2735; the file ids are placeholders. In that case `start-deployAutoCF` exits with code 1 before
Minecraft starts, so Warden reports an image failure even if this text changes.

Recorded 2026-12-18 from a real server (Warden on a homelab, `itzg/minecraft-server:java17`, mc-image-helper 1.82.0):

- `cf_download_403.log`: `AUTO_CURSEFORGE` Homestead (Fabric 1.20.1). `SubtleEffects-fabric-1.20.1-1.15.3.jar`
  belongs to a mod whose author forbids third-party downloads (`allowModDistribution: false`, no `downloadUrl`
  in the API), yet the image tries the CDN, gets 403 five times, and stops before Minecraft starts (exit 1).
  The file is named only in the retry warnings and in `Caused by: FailedRequestException(uri=…)`, about 54
  lines from the end. A jar of that name put in `/downloads` is used instead ("obtained from downloads repo").
