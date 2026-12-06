const test = require('node:test');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const vm = require('node:vm');

function element(tag) {
  return { tag, textContent: '', style: {}, children: [], append(...nodes) { this.children.push(...nodes); },
    replaceChildren(...nodes) { this.children = nodes; },
    set innerHTML(value) { throw new Error('Untrusted text reached HTML parser: ' + value); } };
}
const context = { document: {createElement: element, addEventListener() {}}, window: {location: {href: ''}} };
vm.createContext(context);
vm.runInContext(fs.readFileSync(__dirname + '/script.js', 'utf8'), context);

test('SMS markup and newlines are displayed as text', () => {
  const hostile = '<img src=x onerror="fetch(`/secret`)">\n中文 `literal` $(literal)';
  const node = context.renderSMSMessage({body: hostile, direction: 'incoming', created_at: 'now'});
  assert.equal(node.children[0].textContent, hostile);
  assert.equal(node.children[0].style.whiteSpace, 'pre-wrap');
});

test('Conversation previews stay literal and navigation encodes the number', () => {
  const number = '10086/<script>';
  const body = '<script>stealToken()</script>';
  const node = context.renderConversation({other_party: number, last_message: body});
  assert.equal(node.children[1].textContent, number);
  assert.equal(node.children[2].textContent, body);
  node.onclick();
  assert.equal(context.window.location.href, '/conversation/' + encodeURIComponent(number));
});
