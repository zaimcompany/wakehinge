async function showReleaseDownloads() {
  const section = document.getElementById("downloads");
  const status = document.getElementById("release-status");
  if (!section || !status) return;

  const repository = "zaimcompany/wakehinge";
  const response = await fetch(`https://api.github.com/repos/${repository}/releases/latest`, {
    credentials: "omit",
    redirect: "error",
    referrerPolicy: "no-referrer",
    headers: { Accept: "application/vnd.github+json" },
  });
  if (response.status === 404) {
    status.textContent = section.dataset.noRelease;
    return;
  }
  if (!response.ok) return;

  const release = await response.json();
  const stableTag = /^v(?:0|[1-9]\d*)\.(?:0|[1-9]\d*)\.(?:0|[1-9]\d*)$/;
  if (release?.draft !== false || release.prerelease !== false ||
      typeof release.tag_name !== "string" || !stableTag.test(release.tag_name) ||
      !Array.isArray(release.assets)) return;

  const version = release.tag_name.slice(1);
  status.textContent = section.dataset.releaseTemplate.replace("{version}", version);
  for (const link of section.querySelectorAll("a[data-asset]")) {
    const suffix = link.dataset.asset;
    const prefix = suffix.startsWith("_") ? "wakehinge_" : "wakehinge-";
    const name = prefix + version + suffix;
    const url = `https://github.com/${repository}/releases/download/${release.tag_name}/${name}`;
    const uploaded = release.assets.some(asset =>
      asset?.state === "uploaded" && asset.name === name && asset.browser_download_url === url);
    if (uploaded) {
      link.href = url;
      link.hidden = false;
    }
  }
}

// The static release link stays usable if the API is offline or rate limited.
showReleaseDownloads().catch(() => {});
