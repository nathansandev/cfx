// Run in the VS Code extension host against the unpacked release VSIX.
const assert = require("node:assert/strict");
const vscode = require("vscode");

exports.run = async function () {
  const extension = vscode.extensions.getExtension("nathansan.cfx");
  assert.ok(extension, "Missing CFX extension");
  await extension.activate();
  const doc = await vscode.workspace.openTextDocument({
    language: "cfx", content: "[service]\nport=8080\nport=9000"
  });
  const edits = await vscode.commands.executeCommand("vscode.executeFormatDocumentProvider",
    doc.uri, { tabSize: 2, insertSpaces: true });
  const change = new vscode.WorkspaceEdit();
  change.set(doc.uri, edits);
  assert.ok(await vscode.workspace.applyEdit(change));
  assert.equal(doc.getText(), "[service]\nport = 8080\nport = 9000");
  const completions = await vscode.commands.executeCommand("vscode.executeCompletionItemProvider",
    doc.uri, new vscode.Position(1, 0));
  assert.ok(completions.items.some(item => item.label === "enabled"));
  for (let attempt = 0; attempt < 100; attempt++) {
    const issue = vscode.languages.getDiagnostics(doc.uri).find(d => d.source === "cfxq");
    if (issue) {
      assert.equal(issue.range.start.line, 2);
      assert.equal(issue.range.start.character, 0);
      console.log("CFX extension activation, formatting, completion and validation passed");
      require("node:fs").writeFileSync(process.env.CFX_VSCODE_RESULT, "passed\n");
      return;
    }
    await new Promise(resolve => setTimeout(resolve, 100));
  }
  assert.fail("Timed out waiting for a CFX duplicate-key diagnostic");
};
