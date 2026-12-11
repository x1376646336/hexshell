// Isolated UI smoke check: no SSH, saved assets, or credentials are used.
import assert from 'node:assert/strict';
import { fileURLToPath } from 'node:url';
const { chromium, webkit } = await import(process.env.PLAYWRIGHT_MODULE || 'playwright');
const root = fileURLToPath(new URL('../..', import.meta.url)).replace(/\/$/, '');
const out = root + '/docs/screenshots';
function installFixture() {
  const listeners = {};
  const noop = () => {};
  window.runtime = {
    EventsOnMultiple: (name, handler) => { (listeners[name] ||= []).push(handler); return () => { listeners[name] = listeners[name].filter(x=>x!==handler); }; },
    EventsOff: noop, EventsEmit: (name, data) => (listeners[name] || []).forEach(fn => fn(data)),
    OnFileDrop: noop, OnFileDropOff: noop, WindowSetBackgroundColour: noop,
    WindowSetDarkTheme: noop, WindowSetLightTheme: noop, WindowSetSystemDefaultTheme: noop,
  };
  const settings = {theme:'light',fontSize:13,lineHeight:1.3,scrollback:10000,enableAnimations:true,showRemoteStats:true,sftpPanelWidth:380,categories:['应用服务','基础设施'],highlightRules:[],confirmCloseTab:false};
  const assets = [
    {id:'preview-1',name:'应用服务 · 生产',host:'192.0.2.10',user:'deploy',environment:'prod',category:'应用服务',lastUsedAt:'2026-12-11T08:30:00+08:00'},
    {id:'preview-2',name:'集成测试环境',host:'192.0.2.20',user:'tester',environment:'test',category:'应用服务',lastUsedAt:'2026-12-10T09:20:00+08:00'},
    {id:'preview-3',name:'开发服务器',host:'192.0.2.30',user:'developer',environment:'dev',category:'应用服务',lastUsedAt:'2026-12-09T09:20:00+08:00'},
    {id:'preview-4',name:'运维跳板机',host:'192.0.2.40',user:'ops',environment:'auto',category:'基础设施',lastUsedAt:'2026-12-08T09:20:00+08:00'},
  ].map(a=>({...a,port:22,authType:'agent',enableSftp:true,enabledPureTerm:false,initPath:'/srv/app',proxy:{method:'none'},envVars:[],tunnels:[],updatedAt:a.lastUsedAt}));
  window.__uiFixture = {settings,assets,calls:[],failSave:false};
  const api = {
    Info:async()=>({version:'0.2.0',knownHostsPath:'~/.hexshell/known_hosts'}),
    Settings:async()=>structuredClone(settings), Assets:async()=>assets,
    SaveSettings:async next=>{if(window.__uiFixture.failSave) throw new Error('模拟保存失败'); Object.assign(settings,next);},
    QuickCmds:async()=>[], PendingExternalLaunches:async()=>[], Sessions:async()=>[], SelfTest:async()=>({enabled:false}),
    SetNativeShortcutsEnabled:async()=>{}, ClientLog:async()=>{},
    OpenSession:async options=>{window.__uiFixture.calls.push(['OpenSession',options]);return {id:'fixture-session',assetID:options.assetID};},
    CloseSession:async()=>{}, ReadySession:async id=>{setTimeout(()=>window.runtime.EventsEmit('session:data',{sessionID:id,dataB64:btoa('\x1b[32mHexShell UI preview\x1b[0m\r\nIsolated fixture - no remote connection.\r\n\r\ndeploy@preview:/srv/app $ ')}),100);},
    ResizeSession:async()=>{}, WriteSession:async()=>{}, SessionCwd:async()=>'/srv/app',
    SftpHome:async()=>'/srv/app', SyncHistory:async()=>[], SudoActive:async()=>false,
    SftpList:async()=>['logs','config','application.jar','start.sh','README.md'].map((name,i)=>({name,path:'/srv/app/'+name,dir:i<2,symlink:false,size:i<2?4096:1024*1024*(i+1),mode:i<2?'drwxr-xr-x':'-rw-r--r--',modTime:'2026-12-11 08:00:00'})),
    SessionStats:async()=>({cpuPercent:12,memoryUsed:3*1024**3,memoryTotal:8*1024**3,diskUsed:30*1024**3,diskTotal:100*1024**3,uptimeSeconds:86400*4,networkRxBytes:0,networkTxBytes:0}),
  };
  window.go={main:{App:api}};
}
(async()=>{
 const engine=process.argv[2]||'chrome';
 const browser=await (engine==='webkit'?webkit:chromium).launch(engine==='chrome'?{channel:'chrome',headless:true}:{headless:true,...(process.env.HEXSHELL_WEBKIT_EXECUTABLE ? {executablePath:process.env.HEXSHELL_WEBKIT_EXECUTABLE} : {})});
 const page=await browser.newPage({viewport:{width:1440,height:900},colorScheme:'light'});
 const errors=[];page.on('pageerror',e=>errors.push(e.message));
 await page.addInitScript(installFixture);
 await page.goto(process.env.HEXSHELL_PREVIEW_URL || 'http://127.0.0.1:5173');
 await page.locator('.recent-connection').first().waitFor();
 assert.equal(await page.locator('.recent-connection').count(),4);
 assert.equal(await page.locator('.recent-connection strong').first().textContent(),'应用服务 · 生产');
 assert.equal(await page.locator('.home-summary strong').first().textContent(),'04');
 await page.waitForTimeout(800);
 if(engine==='chrome') await page.screenshot({path:out+'/web-craft-home-light.png'});
 await page.getByRole('button',{name:'切换深色外观'}).click();
 assert.equal(await page.evaluate(()=>window.__uiFixture.settings.theme),'dark');
 await page.waitForTimeout(300);
 if(engine==='chrome') await page.screenshot({path:out+'/web-craft-home-dark.png'});
 await page.evaluate(()=>window.__uiFixture.failSave=true);
 await page.getByRole('button',{name:'切换浅色外观'}).click();
 await page.waitForTimeout(100);
 assert.equal(await page.locator('html').getAttribute('data-theme'),'dark');
 assert.ok((await page.locator('.toast').allTextContents()).some(t=>t.includes('模拟保存失败')));
 await page.evaluate(()=>window.__uiFixture.failSave=false);
 await page.waitForTimeout(12100);
 await page.getByRole('button',{name:'切换浅色外观'}).click();
 await page.locator('.home-card-heading button').click();
 await page.waitForTimeout(80);
 assert.equal(await page.getByRole('textbox',{name:'搜索连接'}).evaluate(el=>el===document.activeElement),true);
 await page.getByRole('textbox',{name:'搜索连接'}).fill('没有匹配的主机');
 assert.equal(await page.locator('.recent-connection').count(),4);
 await page.keyboard.press('Escape');
 await page.keyboard.press('Meta+k');
 await page.waitForTimeout(50);
 assert.equal(await page.getByRole('textbox',{name:'搜索连接'}).inputValue(),'');
 await page.locator('.home-create-button').click();
 await page.locator('.modal').waitFor();
 assert.match(await page.locator('.modal h2').textContent(),/新建/);
 if(engine==='chrome') await page.screenshot({path:out+'/web-craft-connection.png'});
 await page.locator('.modal').getByRole('button',{name:'关闭',exact:true}).click();
 await page.locator('.home-tools button').nth(0).click();
 assert.match(await page.locator('.modal h2').textContent(),/导入/);
 await page.locator('.modal-head button').click();
 await page.locator('.home-tools button').nth(1).click();
 assert.match(await page.locator('.modal h2').textContent(),/快捷命令/);
 await page.locator('.modal-head button').click();
 await page.locator('.home-tools button').nth(2).click();
 assert.match(await page.locator('.modal h2').textContent(),/设置/);
 await page.locator('.modal-head button').click();
 for(const [width,height] of [[1024,640],[800,700],[390,844]]){
  await page.setViewportSize({width,height});
  await page.waitForTimeout(100);
  assert.equal(await page.evaluate(()=>document.documentElement.scrollWidth>innerWidth),false,`overflow ${width}`);
  const content=await page.locator('.workspace-home').evaluate(el=>({client:el.clientWidth,scroll:el.scrollWidth}));
  assert.ok(content.scroll<=content.client+1,`home overflow ${width}: ${JSON.stringify(content)}`);
  if(engine==='chrome'&&width===1024) await page.screenshot({path:out+'/web-craft-compact.png'});
 }
 await page.setViewportSize({width:1440,height:900});
 await page.emulateMedia({reducedMotion:'reduce'});
 assert.equal(await page.locator('.home-heading').evaluate(el=>getComputedStyle(el).animationName),'none');
 assert.ok(await page.locator('.workspace-home').isVisible());
 await page.emulateMedia({reducedMotion:'no-preference'});
 await page.locator('html').evaluate(el=>el.dataset.motion='reduced');
 assert.equal(await page.locator('.home-heading').evaluate(el=>getComputedStyle(el).animationName),'none');
 assert.ok(await page.locator('.workspace-home').isVisible());
 await page.locator('html').evaluate(el=>el.dataset.motion='full');
 await page.locator('.recent-connection').first().click();
 await page.locator('.xterm-screen').waitFor();
 await page.locator('.sftp').waitFor();
 await page.waitForTimeout(400);
 assert.equal(await page.evaluate(()=>window.__uiFixture.calls[0][1].assetID),'preview-1');
 assert.match(await page.locator('.tabs-count').textContent(),/1 个会话/);
 if(engine==='chrome') await page.screenshot({path:out+'/web-craft-session.png'});
 await page.setViewportSize({width:1024,height:640});
 await page.waitForTimeout(100);
 const controls=await page.locator('.session-tools button, .theme-toggle, .session-tabs > .window-tool').evaluateAll(els=>els.map(el=>({label:el.getAttribute('aria-label'),x:el.getBoundingClientRect().x,right:el.getBoundingClientRect().right})));
 for(const c of controls)assert.ok(c.x>=0&&c.right<=1024,`toolbar offscreen ${JSON.stringify(c)}`);
 if(engine==='chrome')await page.screenshot({path:out+'/web-craft-session-compact.png'});
 assert.deepEqual(errors,[]);
 console.log(JSON.stringify({engine,passed:true,checks:['recent ordering/count','search independence','theme persistence/rollback','create/import/commands/settings entry points','search shortcut','1440/1024/800/390 responsive layout','OS and app reduced motion','real Vue terminal/SFTP with isolated bridge','session toolbar fit'],errors}));
 await browser.close();
})().catch(e=>{console.error(e);process.exit(1)});
