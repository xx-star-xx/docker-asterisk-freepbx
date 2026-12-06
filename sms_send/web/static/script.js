function conversationURL(number, device) {
    const path = '/conversation/' + encodeURIComponent(number);
    return device ? path + '?device=' + encodeURIComponent(device) : path;
}
async function smsDevices() {
    const response = await makeAuthenticatedRequest(apiBaseUrl + '/sms/devices');
    const result = await response.json();
    if (!result.success) throw new Error(result.message || '读取线路失败');
    return result.data || [];
}
function textElement(tag, value, className) {
    const element = document.createElement(tag);
    element.textContent = value == null ? '' : String(value);
    if (className) element.className = className;
    return element;
}
function renderConversation(conv) {
    const div = document.createElement('div');
    div.className = 'conversation';
    div.append(textElement('span', formatAsLocalDateTime(conv.last_message_at), 'time'),
        textElement('h3', conv.other_party), textElement('p', conv.last_message));
    if (conv.line_label) div.append(textElement('small', conv.line_label, 'line-label'));
    div.onclick = () => { window.location.href = conversationURL(conv.other_party, conv.device); };
    return div;
}
function renderSMSMessage(msg) {
    const div = document.createElement('div');
    div.className = msg.direction === 'outgoing' ? 'message outgoing' : 'message incoming';
    const body = textElement('p', msg.body);
    body.style.whiteSpace = 'pre-wrap';
    div.append(body, textElement('span', formatAsLocalDateTime(msg.created_at), 'timestamp'));
    return div;
}
function showPlainMessage(container, text) {
    container.replaceChildren(textElement('p', text));
}
async function initBarkSettings() {
    const enabled = document.getElementById('bark-enabled');
    const endpoint = document.getElementById('bark-url');
    const status = document.getElementById('bark-status');
    if (!enabled) return;
    try {
        const response = await makeAuthenticatedRequest(`${apiBaseUrl}/settings/bark`);
        const result = await response.json();
        if (!result.success) throw new Error(result.message || '读取失败');
        enabled.checked = result.data.enabled;
        status.textContent = result.data.configured ? '已保存推送地址；留空可保留现有地址。' : '尚未配置 Bark 推送地址。';
    } catch (error) { status.textContent = error.message || '读取失败'; }
    document.getElementById('bark-save').addEventListener('click', async () => {
        try {
            const response = await makeAuthenticatedRequest(`${apiBaseUrl}/settings/bark`, {
                method: 'PUT', headers: {'Content-Type': 'application/json'},
                body: JSON.stringify({enabled: enabled.checked, url: endpoint.value.trim()})
            });
            const result = await response.json();
            status.textContent = result.message || (result.success ? '已保存' : '保存失败');
            if (result.success) endpoint.value = '';
        } catch (error) { status.textContent = error.message || '保存失败'; }
    });
}

function formatAsLocalDateTime(dateString) {
    return dateString || '';
}

const apiBaseUrl = '/api/v1';

document.addEventListener('DOMContentLoaded', () => {
    const path = window.location.pathname;

    if (path.endsWith('/login') || path.endsWith('/login.html')) {
        initLoginPage();
    } else {
        checkAuthAndInit();
    }
});

async function checkAuthAndInit() {
    const secret = localStorage.getItem('secret');
    if (!secret) {
        window.location.href = '/login';
        return;
    }

    try {
        const response = await fetch(`${apiBaseUrl}/auth/validate`, {
            method: 'POST',
            headers: { 'Content-Type': 'application/json' },
            body: JSON.stringify({ secret: secret })
        });

        if (response.status === 401) throw new Error('Server validation failed');

        const result = await response.json();
        if (result.success) {
            const path = window.location.pathname;
            if (path === '/' || path.endsWith('/index.html')) {
                initConversationsPage();
            } else if (path.startsWith('/conversation/')) {
                initConversationDetailPage();
            }
        } else {
            throw new Error('Invalid secret');
        }
    } catch (error) {
        console.error('Authentication check failed:', error.message);
        localStorage.removeItem('secret');
        window.location.href = '/login';
    }
}

function initLoginPage() {
    const loginBtn = document.getElementById('login-btn');
    const secretInput = document.getElementById('secret-input');

    localStorage.removeItem('secret');

    loginBtn.addEventListener('click', async () => {
        const secret = secretInput.value;
        if (!secret) {
            alert('Please enter the secret key.');
            return;
        }

        try {
            const response = await fetch(`${apiBaseUrl}/auth/validate`, {
                method: 'POST',
                headers: { 'Content-Type': 'application/json' },
                body: JSON.stringify({ secret: secret })
            });
            const result = await response.json();
            if (result.success) {
                localStorage.setItem('secret', secret);
                window.location.href = '/';
            } else {
                alert('Invalid secret key.');
            }
        } catch (error) {
            console.error('Login error:', error);
            alert('An error occurred during login.');
        }
    });
}

async function makeAuthenticatedRequest(url, options = {}) {
    const secret = localStorage.getItem('secret');
    if (!secret) {
        window.location.href = '/login';
        return Promise.reject('No secret found.');
    }

    const headers = new Headers(options.headers || {});
    headers.append('X-Auth-Secret', secret);
    options.headers = headers;

    const response = await fetch(url, options);

    if (response.status === 401) {
        localStorage.removeItem('secret');
        window.location.href = '/login';
        return Promise.reject('Authentication failed.');
    }
    return response;
}

function logout() {
    localStorage.removeItem('secret');
    window.location.href = '/login';
}

let currentPage = 1;
const limit = 10;

function initConversationsPage() {
    initBarkSettings();
    initTelegramSettings();
    const conversationsList = document.getElementById('conversations-list');
    const paginationContainer = document.getElementById('pagination-container');
    const newSmsBtn = document.getElementById('new-sms-btn');
    const modal = document.getElementById('new-sms-modal');
    const closeBtn = document.querySelector('.close-button');
    const sendNewSmsBtn = document.getElementById('send-new-sms-btn');
    const smsDeviceSelect = document.getElementById('sms-device');
    sendNewSmsBtn.disabled = true;
    const logoutBtn = document.getElementById('logout-btn');

    if(logoutBtn) logoutBtn.addEventListener('click', logout);

    async function fetchConversations(page) {
        currentPage = page;
        try {
            const response = await makeAuthenticatedRequest(`${apiBaseUrl}/sms/conversations?page=${page}&limit=${limit}`);
            const result = await response.json();
            if (!result.success) throw new Error(result.message);

            conversationsList.innerHTML = '';
            if (result.data && result.data.length > 0) {
                result.data.forEach(conv => {
                    conversationsList.appendChild(renderConversation(conv));
                });
            } else {
                conversationsList.innerHTML = '<p>No conversations found.</p>';
            }

            renderPagination(result.total, page, limit);
        } catch (error) {
            if (error.message !== 'Authentication failed.' && error.message !== 'No secret found.') {
                 showPlainMessage(conversationsList, `Error loading conversations: ${error.message}`);
            }
        }
    }

    function renderPagination(total, page, limit) {
        const totalPages = Math.ceil(total / limit);
        paginationContainer.innerHTML = '';

        if (totalPages <= 1) return;

        let paginationHtml = '';

        // First and Previous buttons
        paginationHtml += `<button data-page="1" ${page === 1 ? 'disabled' : ''}>First</button>`;
        paginationHtml += `<button data-page="${page - 1}" ${page <= 1 ? 'disabled' : ''}>Previous</button>`;

        // Page numbers
        let startPage = Math.max(1, page - 2);
        let endPage = Math.min(totalPages, page + 2);

        if (startPage > 1) {
            paginationHtml += `<span>...</span>`;
        }

        for (let i = startPage; i <= endPage; i++) {
            paginationHtml += `<button data-page="${i}" class="${i === page ? 'active' : ''}">${i}</button>`;
        }

        if (endPage < totalPages) {
            paginationHtml += `<span>...</span>`;
        }

        // Next and Last buttons
        paginationHtml += `<button data-page="${page + 1}" ${page >= totalPages ? 'disabled' : ''}>Next</button>`;
        paginationHtml += `<button data-page="${totalPages}" ${page === totalPages ? 'disabled' : ''}>Last</button>`;

        paginationContainer.innerHTML = paginationHtml;
    }

    paginationContainer.addEventListener('click', (event) => {
        if (event.target.tagName === 'BUTTON' && event.target.dataset.page) {
            const page = parseInt(event.target.dataset.page, 10);
            if (page !== currentPage) {
                fetchConversations(page);
            }
        }
    });

    newSmsBtn.addEventListener('click', async () => {
        try {
            const lines = await smsDevices();
            if (lines.length === 0) throw new Error('暂无已配置的短信线路');
            smsDeviceSelect.replaceChildren();
            if (lines.length > 1) {
                const choose = textElement('option', '请选择发送线路');
                choose.value = '';
                choose.disabled = true;
                choose.selected = true;
                smsDeviceSelect.append(choose);
            }
            for (const line of lines) {
                const option = textElement('option', line.label);
                option.value = line.id;
                smsDeviceSelect.append(option);
            }
            sendNewSmsBtn.disabled = false;
            modal.style.display = 'block';
        } catch (error) { alert(error.message || '读取线路失败'); }
    });
    closeBtn.addEventListener('click', () => modal.style.display = 'none');
    window.addEventListener('click', (event) => { if (event.target == modal) modal.style.display = 'none'; });

    sendNewSmsBtn.addEventListener('click', async () => {
        const recipient = document.getElementById('recipient-input').value;
        const message = document.getElementById('message-input').value;
        const device = smsDeviceSelect.value;
        if (!device || !recipient || !message) return alert('请选择线路并填写号码和短信内容。');
        sendNewSmsBtn.disabled = true;

        try {
            const response = await makeAuthenticatedRequest(`${apiBaseUrl}/sms/send`, {
                method: 'POST',
                headers: { 'Content-Type': 'application/json' },
                body: JSON.stringify({ device, recipient, message })
            });
            const result = await response.json();
            if (result.success) {
                window.location.href = conversationURL(recipient, device);
            } else {
                throw new Error(result.message);
            }
        } catch (error) {
             if (error.message !== 'Authentication failed.' && error.message !== 'No secret found.') {
                alert(`Failed to send SMS: ${error.message}`);
            }
        } finally { sendNewSmsBtn.disabled = false; }
    });

    fetchConversations(currentPage);
}

function initConversationDetailPage() {
    const numberSpan = document.getElementById('conversation-number');
    const messagesContainer = document.getElementById('messages-container');
    const replyBtn = document.getElementById('reply-btn');
    const replyInput = document.getElementById('reply-message-input');
    const newMessagesIndicator = document.getElementById('new-messages-indicator');
    const number = numberSpan.textContent;
    const device = new URLSearchParams(window.location.search).get('device') || 'quectel0';
    const lineLabel = document.getElementById('conversation-line');
    replyBtn.disabled = true;
    let canReply = false;
    smsDevices().then(lines => {
        const line = lines.find(item => item.id === device);
        lineLabel.textContent = line ? '线路 ' + line.label : '此线路当前不可用，可查看历史短信。';
        canReply = !!line;
        replyBtn.disabled = !canReply;
    }).catch(() => { lineLabel.textContent = '暂时无法读取线路'; });
    const logoutBtn = document.getElementById('logout-btn');

    let isScrolledUp = false;
    let messageCount = 0;

    if(logoutBtn) logoutBtn.addEventListener('click', logout);

    messagesContainer.addEventListener('scroll', () => {
        const atBottom = messagesContainer.scrollHeight - messagesContainer.scrollTop === messagesContainer.clientHeight;
        isScrolledUp = !atBottom;
        if (atBottom) {
            newMessagesIndicator.style.display = 'none';
        }
    });

    newMessagesIndicator.addEventListener('click', () => {
        messagesContainer.scrollTop = messagesContainer.scrollHeight;
        newMessagesIndicator.style.display = 'none';
    });

    async function fetchMessages() {
        try {
            const response = await makeAuthenticatedRequest(`${apiBaseUrl}/sms/conversation/${encodeURIComponent(number)}?device=${encodeURIComponent(device)}`);
            const result = await response.json();
            if (!result.success) throw new Error(result.message);

            if (result.data && result.data.length > messageCount) {
                messagesContainer.innerHTML = '';
                result.data.forEach(msg => {
                    messagesContainer.appendChild(renderSMSMessage(msg));
                });

                if (isScrolledUp) {
                    newMessagesIndicator.style.display = 'block';
                } else {
                    messagesContainer.scrollTop = messagesContainer.scrollHeight;
                }
                messageCount = result.data.length;
            }
        } catch (error) {
            if (error.message !== 'Authentication failed.' && error.message !== 'No secret found.') {
                showPlainMessage(messagesContainer, `Error loading messages: ${error.message}`);
            }
        }
    }

    replyBtn.addEventListener('click', async () => {
        const message = replyInput.value;
        if (!message || !canReply) return;
        replyBtn.disabled = true;

        try {
            const response = await makeAuthenticatedRequest(`${apiBaseUrl}/sms/send`, {
                method: 'POST',
                headers: { 'Content-Type': 'application/json' },
                body: JSON.stringify({ device, recipient: number, message })
            });
            const result = await response.json();
            if (result.success) {
                replyInput.value = '';
                fetchMessages();
            } else {
                throw new Error(result.message);
            }
        } catch (error) {
            if (error.message !== 'Authentication failed.' && error.message !== 'No secret found.') {
                alert(`Failed to send reply: ${error.message}`);
            }
        } finally { replyBtn.disabled = !canReply; }
    });

    fetchMessages();
    setInterval(fetchMessages, 5000);
}

function initTelegramSettings() {
    const panel = document.getElementById('telegram-settings');
    const select = document.getElementById('telegram-device');
    const token = document.getElementById('telegram-token');
    const status = document.getElementById('telegram-status');
    const pair = document.getElementById('telegram-pair');
    const remove = document.getElementById('telegram-remove');
    const binding = document.getElementById('telegram-binding');
    const command = document.getElementById('telegram-code');
    const link = document.getElementById('telegram-bot-link');
    const endpoint = apiBaseUrl + '/settings/telegram';
    let lines = [];
    let ready = false;
    let changing = false;
    let loading = false;

    function render() {
        const line = lines.find(item => item.id === select.value);
        pair.disabled = !line || !ready;
        remove.hidden = !line?.username;
        binding.hidden = !line?.pair_command;
        command.textContent = line?.pair_command || '';
        if (line?.username) {
            link.textContent = '@' + line.username;
            link.href = 'https://t.me/' + encodeURIComponent(line.username);
        }
        if (!line) status.textContent = '暂无已配置的线路。';
        else if (!ready) status.textContent = 'Telegram 代理尚未配置。';
        else if (line.bound) status.textContent = '@' + line.username + ' 已绑定。留空可用原 Token 重新绑定。';
        else if (line.pair_command) status.textContent = '等待 Telegram 私聊绑定。';
        else if (line.username) status.textContent = '绑定码已过期，可留空并重新生成。';
        else status.textContent = '此线路尚未绑定机器人。';
    }

    async function refresh() {
        if (changing || loading) return;
        loading = true;
        try {
            const response = await makeAuthenticatedRequest(endpoint);
            const result = await response.json();
            if (!result.success) throw new Error(result.message);
            if (changing) return;
            const device = select.value;
            lines = result.data.lines;
            ready = result.data.proxy_configured;
            select.replaceChildren(...lines.map(line => {
                const option = textElement('option', line.label);
                option.value = line.id;
                return option;
            }));
            if (lines.some(line => line.id === device)) select.value = device;
            render();
        } catch (error) {
            status.textContent = error.message || '暂时无法读取 Telegram 设置';
        } finally { loading = false; }
    }

    select.addEventListener('change', () => { token.value = ''; render(); });
    document.getElementById('telegram-copy').addEventListener('click', async () => {
        try { await navigator.clipboard.writeText(command.textContent); }
        catch { status.textContent = '请手动复制下方绑定命令。'; }
    });
    async function change(method) {
        if (changing || !select.value) return;
        changing = true;
        pair.disabled = remove.disabled = select.disabled = true;
        status.textContent = method === 'PUT' ? '正在验证机器人…' : '正在解除绑定…';
        try {
            const options = {method};
            if (method === 'PUT') {
                options.headers = {'Content-Type': 'application/json'};
                options.body = JSON.stringify({token: token.value.trim()});
            }
            const response = await makeAuthenticatedRequest(endpoint + '/' + encodeURIComponent(select.value), options);
            const result = await response.json();
            if (!result.success) throw new Error(result.message || '设置保存失败');
            token.value = '';
        } catch (error) {
            changing = false;
            render();
            status.textContent = error.message || '设置保存失败';
            return;
        } finally {
            changing = false;
            select.disabled = remove.disabled = false;
        }
        await refresh();
    }
    pair.addEventListener('click', () => {
        const line = lines.find(item => item.id === select.value);
        if (line?.bound && !confirm('重新绑定会结束当前机器人连接。继续？')) return;
        change('PUT');
    });
    remove.addEventListener('click', () => {
        if (confirm('解除此线路的 Telegram 绑定并删除 Token？')) change('DELETE');
    });
    panel.addEventListener('toggle', () => { if (panel.open) refresh(); });
    setInterval(() => {
        if (panel.open && lines.some(line => line.pair_command)) refresh();
    }, 3000);
    pair.disabled = true;
}
