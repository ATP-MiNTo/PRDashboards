import { readFileSync } from "node:fs";
import { expect, test, type Page } from "@playwright/test";
import {
  APP,
  clearHistory,
  configure,
  disconnectAll,
  resetFakes,
  signIn,
} from "./helpers";

// History on the server: the one-time import of the past year, the CSV export, and a merge made
// from the dashboard that is still there after a reload.

test.beforeAll(async ({ browser, request }) => {
  const page = await (await browser.newContext()).newPage();
  await resetFakes(request);
  await signIn(page, "history");
  await disconnectAll(page);
  await page.goto(APP + "/setup/");
  await page.getByLabel("Personal access token").fill("ghp_classic_ok");
  await page.getByRole("button", { name: "Validate and save" }).click();
  await expect(page.getByText("Connected as octocat")).toBeVisible();
  await page.goto(APP + "/accounts/");
  await page.getByRole("link", { name: "Connect Jira" }).click();
  await expect(page.getByRole("status")).toHaveText("Jira is connected.");
  await page.context().close();
});

test.beforeEach(async ({ page, request }) => {
  await resetFakes(request);
  clearHistory();
  await signIn(page, "history");
  await page.goto(APP + "/");
  await expect(async () => {
    await page.getByRole("button", { name: "Refresh", exact: true }).click();
    await expect(
      page.locator("article[data-pr]").filter({ hasText: "Bump dependencies" }),
    ).toBeVisible({ timeout: 3000 });
  }).toPass({ intervals: [1000, 2000, 3000], timeout: 15_000 });
});

const openHistory = async (page: Page) => {
  await page.getByRole("button", { name: "History" }).click();
  return page.getByRole("region", { name: "Merged pull requests" });
};

test("imports the past year, lists it by range and exports the rows as CSV", async ({
  page,
  request,
}) => {
  await configure(request, "github", { past: true });
  const history = await openHistory(page);
  await expect(
    page.getByText(/Nothing merged in this range yet/),
  ).toBeVisible();
  await expect(history.getByRole("listitem")).toHaveCount(0);

  await page.getByRole("button", { name: "Import past year" }).first().click();
  await expect(page.getByText("Imported 3 pull requests")).toBeVisible();
  await expect(
    page.getByRole("button", { name: /Import past year|Importing/ }),
  ).toHaveCount(0);

  // The default range is 30 days: only the pull request merged 10 days ago.
  await expect(history.getByText("INP-101 Old login fix")).toBeVisible();
  await expect(history.getByText("OPS-12 Rotate staging keys")).toHaveCount(0);

  await page.getByRole("button", { name: /^Range,/ }).click();
  await page
    .getByRole("dialog", { name: "Choose a range" })
    .getByRole("button", { name: "Last 12 months" })
    .click();
  await expect(history.getByText("OPS-12 Rotate staging keys")).toBeVisible();
  await expect(history.getByText("Clean up the build")).toBeVisible();
  await expect(history.getByLabel("3 merged")).toBeVisible();
  await expect(history.getByText(/INP-101 left in/)).toBeVisible();

  // A tile filters the list, and the export is exactly what the list shows.
  await page
    .getByRole("group", { name: "Summary" })
    .getByRole("button", { name: /Tickets/ })
    .click();
  await expect(history.getByLabel("2 merged")).toBeVisible();
  const [download] = await Promise.all([
    page.waitForEvent("download"),
    (async () => {
      await page.getByRole("button", { name: "Export" }).click();
      await page.getByRole("menuitem", { name: "PRs (CSV)" }).click();
    })(),
  ]);
  expect(download.suggestedFilename()).toMatch(
    /^prdash-prs-\d{4}-\d{2}-\d{2}-to-\d{4}-\d{2}-\d{2}\.csv$/,
  );
  const path = await download.path();
  const text = readFileSync(path, "utf8");
  expect(text.startsWith("\uFEFF")).toBe(true);
  const lines = text.slice(1).split("\r\n");
  expect(lines[0]).toBe(
    "Merged at,Repository,Number,Title,Author,Lines added,Lines removed,Role,Tickets,Source,URL",
  );
  expect(lines).toHaveLength(4);
  expect(text).toContain("INP-101 Old login fix");
  expect(text).toContain("OPS-12");
  expect(text).not.toContain("Clean up the build");
  expect(text).toContain("https://github.com/acme/web/pull/90");
  expect(text).toContain(",import,");
});

test("a merge made from the dashboard is in History after a reload", async ({
  page,
}) => {
  const row = page
    .locator("article[data-pr]")
    .filter({ hasText: "Bump dependencies" });
  await row.getByRole("button", { name: "Merge", exact: true }).click();
  const panel = page.getByRole("dialog", { name: "Merge acme/api #9?" });
  await panel
    .getByRole("checkbox", { name: "Merge without moving any ticket" })
    .check();
  await panel.getByRole("button", { name: "Merge without ticket" }).click();
  await expect(
    page.locator("article[data-pr]").filter({ hasText: "Bump dependencies" }),
  ).toHaveCount(0);

  await page.reload();
  const history = await openHistory(page);
  await expect(history.getByText("Bump dependencies")).toBeVisible();
  await expect(history.getByText("acme/api #9 · priya")).toBeVisible();
  await expect(history.getByText("No Jira link")).toBeVisible();
  await expect(history.getByText(/^Merged (just now|\d+m ago)$/)).toBeVisible();
});
