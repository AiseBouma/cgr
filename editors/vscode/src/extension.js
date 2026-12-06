// The VS Code extension of cgr: colours (syntaxes/), editor behaviour (language-configuration.json), snippets, and the
// language server (cgrc -lsp): errors while you type, hover, go to definition, references, rename, completion, the
// outline, formatting (as cgrc fmt) and "run test" lenses in _test.cgr files. Everything the language knows lives in
// the server; this client passes on what it announces and runs cgrc in a terminal for the commands. Debugging is a
// debug adapter of its own (src/debugAdapter.js, with debug/cgr_gdb.py in gdb).
'use strict';

const vscode = require('vscode');
const { LanguageClient } = require('vscode-languageclient/node');

let client = null;
let output = null;

function compilerPath() {
    const p = vscode.workspace.getConfiguration('cgr').get('compilerPath');
    return p && p.trim() !== '' ? p : 'cgrc';
}

async function startClient(context) {
    const command = compilerPath();
    const serverOptions = {
        // (no transport: with TransportKind.stdio the client would add --stdio; cgrc -lsp always uses stdin/stdout)
        run: { command, args: ['-lsp'] },
        debug: { command, args: ['-lsp'] },
    };
    const clientOptions = {
        documentSelector: [{ scheme: 'file', language: 'cgr' }],
        outputChannel: output,
        // translation tables change what a program means: check again when one is saved
        synchronize: { fileEvents: vscode.workspace.createFileSystemWatcher('**/translations/*.txt') },
    };
    client = new LanguageClient('cgr', 'cgr', serverOptions, clientOptions);
    try {
        await client.start();
    } catch (err) {
        client = null;
        const choice = await vscode.window.showErrorMessage(
            `cgr: cannot start the language server "${command} -lsp" (${err.message || err}). ` +
            'Put cgrc in your PATH, or set cgr.compilerPath to the full path of cgrc.',
            'Open settings');
        if (choice === 'Open settings') {
            vscode.commands.executeCommand('workbench.action.openSettings', 'cgr.compilerPath');
        }
    }
}

async function stopClient() {
    if (client) {
        const c = client;
        client = null;
        try { await c.stop(); } catch (_) { /* already gone */ }
    }
}

// resolveDebugConfiguration fills in a launch configuration: F5 without launch.json debugs the open .cgr file; the
// compiler and gdb come from the settings cgr.compilerPath and cgr.gdbPath.
function resolveDebugConfiguration(folder, config) {
    if (!config.type && !config.request && !config.name) {
        const editor = vscode.window.activeTextEditor;
        if (editor && editor.document.languageId === 'cgr') {
            // (keep what VS Code put in, such as noDebug for Run Without Debugging)
            config = { ...config, type: 'cgr', request: 'launch', name: 'Debug cgr program', program: '${file}' };
        }
    }
    if (!config.program) {
        return vscode.window.showErrorMessage('cgr: no program to debug (set "program" to the .cgr file with main)').then(() => undefined);
    }
    config.cgrc = config.cgrc || compilerPath();
    if (!config.gdb) {
        const g = vscode.workspace.getConfiguration('cgr').get('gdbPath');
        config.gdb = g && g.trim() !== '' ? g : 'gdb';
    }
    return config;
}

async function activate(context) {
    output = vscode.window.createOutputChannel('cgr');
    context.subscriptions.push(output);
    context.subscriptions.push(vscode.commands.registerCommand('cgr.restartServer', async () => {
        await stopClient();
        await startClient(context);
    }));
    context.subscriptions.push(vscode.commands.registerCommand('cgr.run', () => runFile('-run')));
    // debugging: the adapter (src/debugAdapter.js) builds with cgrc -g and runs the program under gdb
    context.subscriptions.push(vscode.debug.registerDebugConfigurationProvider('cgr', { resolveDebugConfiguration }));
    context.subscriptions.push(vscode.commands.registerCommand('cgr.debug', async () => {
        const editor = vscode.window.activeTextEditor;
        if (!editor || editor.document.languageId !== 'cgr') {
            vscode.window.showErrorMessage('cgr: open the .cgr file with main to debug it');
            return;
        }
        await editor.document.save();
        const folder = vscode.workspace.getWorkspaceFolder(editor.document.uri);
        const name = editor.document.fileName.split(/[\\/]/).pop();
        vscode.debug.startDebugging(folder, { type: 'cgr', request: 'launch', name: 'Debug ' + name, program: editor.document.fileName });
    }));
    context.subscriptions.push(vscode.commands.registerCommand('cgr.build', () => runFile('')));
    context.subscriptions.push(vscode.commands.registerCommand('cgr.bindings', () => runFile('bindings')));
    context.subscriptions.push(vscode.commands.registerCommand('cgr.appDev', () => runApp('dev')));
    context.subscriptions.push(vscode.commands.registerCommand('cgr.appBuild', () => runApp('build')));
    // cgr.runTest(path, name): from the lenses above the tests ("" = every test of the file)
    context.subscriptions.push(vscode.commands.registerCommand('cgr.runTest', (path, name) => runTests(path, name)));
    context.subscriptions.push(vscode.commands.registerCommand('cgr.testFile', () => {
        const editor = vscode.window.activeTextEditor;
        if (editor && editor.document.fileName.endsWith('_test.cgr')) {
            runTests(editor.document.fileName, '');
        } else {
            vscode.window.showInformationMessage('cgr: open a _test.cgr file first');
        }
    }));
    context.subscriptions.push(vscode.commands.registerCommand('cgr.test', () => {
        const editor = vscode.window.activeTextEditor;
        if (!editor || editor.document.languageId !== 'cgr') {
            vscode.window.showInformationMessage('cgr: open a .cgr file first');
            return;
        }
        runTests(require('path').dirname(editor.document.fileName), '');
    }));
    context.subscriptions.push(vscode.workspace.onDidChangeConfiguration(async (e) => {
        if (e.affectsConfiguration('cgr.compilerPath')) {
            await stopClient();
            await startClient(context);
        }
    }));
    // format on save: asked of the language server directly, so it works whatever editor.formatOnSave,
    // editor.formatOnSaveMode or editor.defaultFormatter say (and formatting twice changes nothing)
    context.subscriptions.push(vscode.workspace.onWillSaveTextDocument((e) => {
        if (e.document.languageId === 'cgr' && e.reason !== vscode.TextDocumentSaveReason.AfterDelay &&
            vscode.workspace.getConfiguration('cgr', e.document).get('formatOnSave', true)) {
            e.waitUntil(formatEdits(e.document));
        }
    }));
    await startClient(context);
}

// formatEdits gives the edits that format a document (none if the server is not running or the file has syntax
// errors); a failure never stops the save.
async function formatEdits(document) {
    if (!client || !client.isRunning()) {
        return [];
    }
    try {
        const edits = await client.sendRequest('textDocument/formatting', {
            textDocument: { uri: client.code2ProtocolConverter.asUri(document.uri) },
            options: { tabSize: 4, insertSpaces: false },
        });
        return (await client.protocol2CodeConverter.asTextEdits(edits)) || [];
    } catch (_) {
        return [];
    }
}

// quote quotes a word for the shell of the terminal.
const quote = (s) => (process.platform === 'win32' ? `"${s}"` : `'${s.replace(/'/g, "'\\''")}'`);

// compilerCommand gives the compiler as the start of a command line in the terminal: PowerShell (the default terminal
// on Windows) needs & before a quoted command, and a plain name needs no quotes.
function compilerCommand() {
    const c = compilerPath();
    if (process.platform !== 'win32') {
        return quote(c);
    }
    return /\s/.test(c) ? `& "${c}"` : c;
}

// terminal gives the terminal named cgr (made the first time).
function terminal() {
    let term = vscode.window.terminals.find((t) => t.name === 'cgr');
    if (!term) {
        term = vscode.window.createTerminal('cgr');
    }
    term.show(true);
    return term;
}

// runTests runs cgrc test -v for a test file or directory, only the test name if one is given.
async function runTests(path, name) {
    await vscode.workspace.saveAll(false);
    const run = name ? ` -run ${quote('^' + name + '$')}` : '';
    terminal().sendText(`${compilerCommand()} test -v${run} ${quote(path)}`);
}

// runFile compiles (and with -run runs) the program of the current file in a terminal; with bindings it writes
// bindings.js for it (cgrc bindings).
async function runFile(flag) {
    const editor = vscode.window.activeTextEditor;
    if (!editor || editor.document.languageId !== 'cgr') {
        vscode.window.showInformationMessage('cgr: open a .cgr file first');
        return;
    }
    await editor.document.save();
    const file = editor.document.fileName;
    terminal().sendText(`${compilerCommand()} ${flag} ${quote(file)}`);
}

// runApp runs cgrc app dev or cgrc app build for the app of the current file (its directory), or of the workspace.
async function runApp(what) {
    await vscode.workspace.saveAll(false);
    const editor = vscode.window.activeTextEditor;
    let dir = editor && editor.document.languageId === 'cgr' ? require('path').dirname(editor.document.fileName) : undefined;
    if (!dir && vscode.workspace.workspaceFolders) {
        dir = vscode.workspace.workspaceFolders[0].uri.fsPath;
    }
    if (!dir) {
        vscode.window.showInformationMessage('cgr: open the main.cgr of an app first');
        return;
    }
    terminal().sendText(`${compilerCommand()} app ${what} ${quote(dir)}`);
}

async function deactivate() {
    await stopClient();
}

module.exports = { activate, deactivate };
