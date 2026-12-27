// SPDX-License-Identifier: Apache-2.0
import { repositoryPage } from "../src/repository-page";

// mountSkills opens smana/maku's page on its Skills tab, in an install that serves skills and no policies.
export async function mountSkills(app: HTMLElement, get: typeof fetch, skill = ""): Promise<void> {
  history.replaceState(null, "", `/policies/smana/maku?tab=skills${skill ? `&skill=${skill}` : ""}`);
  const install = JSON.stringify({ unsafe: [], capabilities: { policies: false, skills: true } });
  await repositoryPage(app, "smana/maku", ((url: string, init?: RequestInit) =>
    url === "/api/install" ? Promise.resolve(new Response(install, { status: 200 })) : get(url, init)) as typeof fetch);
  await new Promise((r) => setTimeout(r)); // the tab draws itself after the page
}
