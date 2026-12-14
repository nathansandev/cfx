'use strict';

const vscode = require('vscode');
const { spawn } = require('node:child_process');
const { existsSync } = require('node:fs');
const path = require('node:path');
const { analyze, formatText } = require('./editing');

const types = ['string', 'int', 'float', 'bool', 'number', 'null', 'array', 'table'];
const commonKeys = ['name', 'enabled', 'host', 'port', 'path', 'timeout', 'retries', 'environment', 'log_level', 'features'];
const isCfx = doc => doc.languageId === 'cfx';
const linesOf = doc => doc.getText().split(/\r?\n/);

function parserDiagnostic(doc, error) {
  const match = /^cfxq: ([1-9]\d*):([1-9]\d*): /.exec(error);
  let range = new vscode.Range(0, 0, 0, 0);
  if (match && Number(match[1]) <= doc.lineCount) {
    const line = Number(match[1]) - 1;
    const text = doc.lineAt(line).text;
    // CFX counts Unicode scalars from 1. VS Code counts UTF-16 units from 0.
    let start = line === 0 && text.startsWith('\uFEFF') ? 1 : 0;
    for (let col = 1; col < Number(match[2]) && start < text.length; col++) {
      start += text.codePointAt(start) > 0xffff ? 2 : 1;
    }
    const end = Math.min(text.length, start + (text.codePointAt(start) > 0xffff ? 2 : 1));
    range = new vscode.Range(line, start, line, end);
  }
  return new vscode.Diagnostic(range, match ? error.slice(match[0].length) : error);
}

function registerValidation(context) {
  const diagnostics = vscode.languages.createDiagnosticCollection('cfx');
  const pending = new Map();
  const bundled = path.join(__dirname, 'bin', process.platform === 'win32' ? 'cfxq.exe' : 'cfxq');

  function cancel(doc) {
    const job = pending.get(doc);
    if (!job) return;
    pending.delete(doc);
    clearTimeout(job.timer);
    job.child?.kill();
  }

  function validate(doc, manual = false) {
    if (!isCfx(doc)) return;
    cancel(doc);
    const job = { version: doc.version };
    pending.set(doc, job);
    function finish(error, unavailable = false) {
      if (pending.get(doc) !== job) return;
      pending.delete(doc);
      if (doc.isClosed || job.version !== doc.version) return;
      diagnostics.delete(doc.uri);
      if (unavailable) {
        if (manual) vscode.window.showWarningMessage(error);
      } else if (error) {
        const diagnostic = parserDiagnostic(doc, error);
        diagnostic.source = 'cfxq';
        diagnostics.set(doc.uri, [diagnostic]);
        if (manual) vscode.commands.executeCommand('workbench.actions.view.problems');
      } else if (manual) {
        vscode.window.showInformationMessage('CFX validation passed.');
      }
    }
    job.timer = setTimeout(() => {
      const command = vscode.workspace.getConfiguration('cfx').get('executable') ||
        (existsSync(bundled) ? bundled : 'cfxq');
      const failure = () => finish('CFX validation unavailable. Check cfx.executable or install cfxq.', true);
      try {
        // The empty query parses stdin without serializing the document.
        const child = job.child = spawn(command, ['--mode', 'cfx', 'empty', '-'], {
          windowsHide: true, stdio: ['pipe', 'ignore', 'pipe'], timeout: 15000
        });
        let stderr = '';
        child.stderr.setEncoding('utf8');
        child.stderr.on('data', chunk => { if (stderr.length < 8192) stderr += chunk; });
        child.on('error', failure);
        child.stdin.on('error', err => { if (err.code !== 'EPIPE') failure(); });
        child.on('close', code => {
          if (code === 0) finish();
          else if (code === 1 && stderr.trim()) finish(stderr.trim());
          else failure();
        });
        child.stdin.end(doc.getText());
      } catch { failure(); }
    }, manual ? 0 : 300);
  }

  context.subscriptions.push(diagnostics,
    new vscode.Disposable(() => { for (const doc of pending.keys()) cancel(doc); }),
    vscode.workspace.onDidOpenTextDocument(doc => validate(doc)),
    vscode.workspace.onDidChangeTextDocument(e => validate(e.document)),
    vscode.workspace.onDidChangeConfiguration(e => {
      if (e.affectsConfiguration('cfx.executable')) vscode.workspace.textDocuments.forEach(doc => validate(doc));
    }),
    vscode.workspace.onDidCloseTextDocument(doc => {
      cancel(doc);
      diagnostics.delete(doc.uri);
    }),
    vscode.commands.registerCommand('cfx.validate', () => {
      const doc = vscode.window.activeTextEditor?.document;
      if (doc && isCfx(doc)) validate(doc, true);
    }));
  vscode.workspace.textDocuments.forEach(doc => validate(doc));
}

function registerCompletions(context) {
  const history = new Map(context.workspaceState.get('fields', []));
  // Older builds cached literal configuration values across workspaces.
  for (const key of ['learnedCfxWords', 'cfx-completions']) void context.globalState.update(key, undefined);
  context.subscriptions.push(vscode.workspace.onDidSaveTextDocument(doc => {
    if (!isCfx(doc) || !vscode.workspace.getWorkspaceFolder(doc.uri)) return;
    for (const [section, keys] of analyze(linesOf(doc)).fields) {
      const merged = new Set([...(history.get(section) || []), ...keys]);
      history.delete(section);
      history.set(section, [...merged].slice(-200));
    }
    while (history.size > 250) history.delete(history.keys().next().value);
    void context.workspaceState.update('fields', [...history]);
  }));

  const kind = vscode.CompletionItemKind;
  context.subscriptions.push(vscode.languages.registerCompletionItemProvider('cfx', {
    provideCompletionItems(doc, position) {
      const { fields, strings, context: cursor } = analyze(linesOf(doc), position);
      if (!cursor || cursor.inside) return [];
      const { code, section, used, eq } = cursor;
      const items = [];
      function add(label, category, detail, snippet) {
        const item = new vscode.CompletionItem(label, category);
        item.detail = detail;
        if (snippet) item.insertText = new vscode.SnippetString(snippet);
        items.push(item);
        return item;
      }
      const header = /^\s*\[\[?\s*([^\]]*)$/.exec(code);
      if (header) {
        for (const name of new Set([...fields.keys(), ...history.keys()])) {
          if (!name) continue;
          const item = add(name, kind.Module, 'CFX section');
          item.range = new vscode.Range(position.translate(0, -header[1].length), position);
        }
      } else if (eq < 0 && /:\s*[A-Za-z]*$/.test(code)) {
        for (const type of types) add(type, kind.TypeParameter, 'CFX type assertion');
      } else if (eq >= 0) {
        if (!/^\s*[a-z]*$/i.test(code.slice(eq + 1))) return [];
        const left = code.slice(0, eq).trim();
        const assertion = /:\s*([A-Za-z]+)$/.exec(left);
        const type = assertion?.[1].toLowerCase();
        const key = left.slice(0, assertion?.index ?? left.length).trim();
        if (!type || type === 'bool') {
          for (const value of ['true', 'false']) add(value, kind.Constant, 'Boolean');
        }
        if (!type || type === 'null') add('null', kind.Constant, 'Null');
        if (!type || type === 'string') {
          for (const value of strings.get(key) || []) add(value, kind.Value, 'Used for this key in this file');
        }
        const examples = [
          ['string', '""', '"$1"'], ['int', '0', '$1'], ['float', '0.0', '$1'],
          ['array', '[]', '[$1]'], ['table', '{}', '{ $1 = "$2" }']
        ];
        for (const [name, label, template] of examples) {
          if (!type || type === name || (type === 'number' && ['int', 'float'].includes(name))) {
            add(label, kind.Snippet, 'CFX ' + name, name === 'int' || name === 'float' ? undefined : template);
          }
        }
      } else if (/^\s*[\w.-]*$/.test(code)) {
        const known = new Set([...(fields.get(section) || []), ...(history.get(section) || [])]);
        const prefix = code.trim().slice(0, code.trim().lastIndexOf('.') + 1);
        for (const key of new Set([...known, ...commonKeys])) {
          if (used.has(key) || !key.startsWith(prefix) || key === prefix) continue;
          const item = add(key.slice(prefix.length), kind.Field, known.has(key) ? 'Known field' : 'Common key');
          item.sortText = (known.has(key) ? '0' : '1') + key;
        }
      }
      return items;
    }
  }, '.', ':', '=', '['));
}

function activate(context) {
  registerValidation(context);
  registerCompletions(context);
  context.subscriptions.push(vscode.languages.registerDocumentFormattingEditProvider('cfx', {
    provideDocumentFormattingEdits(doc) {
      const source = doc.getText();
      const formatted = formatText(source);
      if (formatted === source) return [];
      return [vscode.TextEdit.replace(new vscode.Range(doc.positionAt(0), doc.positionAt(source.length)), formatted)];
    }
  }), vscode.commands.registerCommand('cfx.format', () => {
    if (vscode.window.activeTextEditor?.document.languageId === 'cfx') {
      return vscode.commands.executeCommand('editor.action.formatDocument');
    }
  }));
}

module.exports = { activate };
