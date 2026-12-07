import { expect, test, SEED } from "./fixtures";
import { FormPage } from "../pages";

// TKT-JM663OU: the form saves a rows edit as row ops, so two people who edit
// different rows of one entity both keep their change. Before, the second
// save sent the whole list and was refused as a field conflict.

const TASK = SEED.tasks.refactorAuth;

interface Task {
  properties: { checklist?: Array<{ key?: string; item?: string }> };
}

test.describe("rows edited by two pages", () => {
  test("both edits to different rows are kept", async ({
    appPage,
    api,
    serverUrl,
  }) => {
    await api.updateEntity("tasks", TASK, {
      checklist: [{ item: "one" }, { item: "two" }],
    });

    const first = new FormPage(appPage);
    const secondPage = await appPage.context().newPage();
    await secondPage.goto(serverUrl);
    const second = new FormPage(secondPage);
    await first.navigateToEditForm("task_checklist", TASK);
    await second.navigateToEditForm("task_checklist", TASK);

    const a = await first.fillRowsCellAndWaitForPatch(
      "tasks",
      TASK,
      "checklist",
      0,
      "item",
      "one (first)",
    );
    expect(a.ok()).toBe(true);

    const b = await second.fillRowsCellAndWaitForPatch(
      "tasks",
      TASK,
      "checklist",
      1,
      "item",
      "two (second)",
    );
    expect(b.ok()).toBe(true);

    const task = (await api.getEntity("tasks", TASK)) as unknown as Task;
    expect(task.properties.checklist?.map((r) => r.item)).toEqual([
      "one (first)",
      "two (second)",
    ]);
  });
});
