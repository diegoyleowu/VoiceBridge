import AppKit
import Network
import CoreImage

let port = 48627
let defaults = UserDefaults.standard
let page = try! Data(contentsOf: Bundle.main.url(forResource:"index",withExtension:"html")!)
func address() -> String {
    var head: UnsafeMutablePointer<ifaddrs>?
    guard getifaddrs(&head)==0 else {return ""}
    defer {freeifaddrs(head)}
    var fallback=""
    var item=head
    while let node=item {
        defer {item=node.pointee.ifa_next}
        let name=String(cString:node.pointee.ifa_name)
        let flags=Int32(node.pointee.ifa_flags)
        guard name.hasPrefix("en"),
              (flags & IFF_UP) != 0,
              (flags & IFF_RUNNING) != 0,
              let addr=node.pointee.ifa_addr, addr.pointee.sa_family==AF_INET else {continue}
        var host=[CChar](repeating:0,count:64)
        getnameinfo(addr,socklen_t(addr.pointee.sa_len),&host,64,nil,0,NI_NUMERICHOST)
        let ip=String(cString:host)
        let parts=ip.split(separator:".")
        let isPrivate=ip.hasPrefix("10.") || ip.hasPrefix("192.168.") || (ip.hasPrefix("172.") && parts.count>=2 && (16...31).contains(Int(parts[1]) ?? 0))
        guard isPrivate else {continue}
        if name=="en0" {return ip}
        if fallback.isEmpty {fallback=ip}
    }
    return fallback
}
func json(_ obj:[String:Any])->Data {try! JSONSerialization.data(withJSONObject:obj)}
func press(_ code:CGKeyCode, _ flags:CGEventFlags) {
    let src=CGEventSource(stateID:.privateState)
    for down in [true,false] {
        if let event=CGEvent(keyboardEventSource:src,virtualKey:code,keyDown:down) {
            event.flags=flags
            event.post(tap:.cghidEventTap)
        }
        if down {usleep(12000)}
    }
}
class Receiver:NSObject,NSApplicationDelegate {
    var tray:NSStatusItem!
    var window:NSWindow!
    var listener:NWListener?
    var ip=""
    var key=defaults.string(forKey:"pair") ?? UUID().uuidString
    var token="", recipient:pid_t=0, deadline=Date.distantPast
    var recent=[String:Data]()
    var lastWrite=Date.distantPast
    var lastTrusted=AXIsProcessTrusted()
    let blocked:Set<String>=["com.apple.finder","io.github.diegoyleowu.VoiceBridge","com.apple.systempreferences","com.apple.loginwindow","com.apple.SecurityAgent","com.apple.ScreenSaver.Engine"]
    var url:String {"http://"+ip+":48627/"}
    func applicationDidFinishLaunching(_ notice:Notification){
        defaults.set(key,forKey:"pair")
        tray=NSStatusBar.system.statusItem(withLength:NSStatusItem.squareLength)
        tray.button?.image=NSImage(systemSymbolName:"mic.fill",accessibilityDescription:"VoiceBridge")
        tray.button?.toolTip="VoiceBridge"
        let menu=NSMenu()
        for (name,action) in [("手机扫码配对",#selector(show)),("开启辅助功能",#selector(permission)),("更换配对码并断开旧设备",#selector(reset)),("退出 VoiceBridge",#selector(quit))] {
            menu.addItem(withTitle:name,action:action,keyEquivalent:"").target=self
        }
        tray.menu=menu
        window=NSWindow(contentRect:NSRect(x:0,y:0,width:390,height:472),styleMask:[.titled,.closable],backing:.buffered,defer:false)
        window.title="VoiceBridge";window.isReleasedWhenClosed=false;window.center()
        connect()
        Timer.scheduledTimer(withTimeInterval:2,repeats:true){[weak self] _ in
            guard let self else{return}
            let trusted=AXIsProcessTrusted()
            if address() != self.ip || self.listener==nil {self.connect()}
            else if trusted != self.lastTrusted {
                self.lastTrusted=trusted
                if self.window.isVisible {self.show()}
            }
        }
        if !CommandLine.arguments.contains("--quiet"){show()}
    }
    func applicationShouldHandleReopen(_ sender:NSApplication,hasVisibleWindows flag:Bool)->Bool {show();return true}
    @objc func quit(){NSApp.terminate(nil)}
    @objc func reset(){
        key=UUID().uuidString;defaults.set(key,forKey:"pair");token="";recent.removeAll();show()
    }
    @objc func permission(){
        NSWorkspace.shared.open(URL(string:"x-apple.systempreferences:com.apple.preference.security?Privacy_Accessibility")!)
        let opts=["AXTrustedCheckOptionPrompt":true] as CFDictionary
        _=AXIsProcessTrustedWithOptions(opts)
    }
    @objc func show(){
        let view=NSView(frame:NSRect(x:0,y:0,width:390,height:472))
        window.contentView=view
        func label(_ text:String,_ y:Int,_ size:CGFloat){
            let f=NSTextField(labelWithString:text);f.alignment = .center
            f.font = .systemFont(ofSize:size,weight:size>17 ? .semibold:.regular)
            f.frame=NSRect(x:5,y:y,width:380,height:28);view.addSubview(f)
        }
        label("用 vivo 手机扫码连接",422,21)
        label("手机和 Mac 连接同一个 Wi-Fi，用浏览器打开",391,14)
        if !ip.isEmpty,listener?.state == .ready {
            let f=CIFilter(name:"CIQRCodeGenerator")!
            f.setValue(Data((url+"#"+key).utf8),forKey:"inputMessage")
            f.setValue("M",forKey:"inputCorrectionLevel")
            let ci=f.outputImage!.transformed(by:CGAffineTransform(scaleX:6,y:6))
            let qr=NSImageView(frame:NSRect(x:65,y:136,width:260,height:260))
            qr.wantsLayer=true;qr.layer?.backgroundColor=NSColor.white.cgColor
            qr.image=NSImage(cgImage:CIContext().createCGImage(ci,from:ci.extent)!,size:ci.extent.size)
            qr.imageScaling = .scaleNone;view.addSubview(qr)
            label("已就绪 · "+ip,108,14)
        }else{label(ip.isEmpty ? "请连接局域网":"正在启动，请稍候",235,16)}
        label("先点 Mac 输入框，再用手机键盘的麦克风说话",80,14)
        let trusted=AXIsProcessTrusted(); lastTrusted=trusted
        let b=NSButton(title:trusted ? "已开启自动粘贴":"开启自动粘贴 · 辅助功能",target:self,action:#selector(permission))
        b.frame=NSRect(x:70,y:33,width:250,height:36);view.addSubview(b)
        window.makeKeyAndOrderFront(nil);NSApp.activate(ignoringOtherApps:true)
    }
    func connect(){
        listener?.cancel();listener=nil;ip=address()
        guard !ip.isEmpty else{return}
        let config=NWParameters.tcp
        config.requiredLocalEndpoint = .hostPort(host:NWEndpoint.Host(ip),port:NWEndpoint.Port(rawValue:UInt16(port))!)
        guard let service=try? NWListener(using:config) else{return}
        listener=service
        service.stateUpdateHandler={ [weak self,weak service] state in
            guard let self, self.listener === service else{return}
            if case .failed=state{self.listener=nil}
            if self.window.isVisible {self.show()}
        }
        service.newConnectionHandler={c in
            c.start(queue:.main)
            DispatchQueue.main.asyncAfter(deadline:.now()+15){c.cancel()}
            self.read(c,Data())
        }
        service.start(queue:.main)
    }
    func reply(_ c:NWConnection,_ data:Data,_ code:Int=200,_ type:String="application/json"){
        let header="HTTP/1.1 \(code) \(code==200 ? "OK":"Denied")\r\nContent-Type: \(type); charset=utf-8\r\nContent-Length: \(data.count)\r\nCache-Control: no-store\r\nX-Frame-Options: DENY\r\nReferrer-Policy: no-referrer\r\nConnection: close\r\n\r\n"
        c.send(content:Data(header.utf8)+data,completion:.contentProcessed{_ in c.cancel()})
    }
    func read(_ c:NWConnection,_ prior:Data){
        c.receive(minimumIncompleteLength:1,maximumLength:65536){ chunk,_,done,error in
            guard let chunk,error==nil,prior.count+chunk.count<=65536 else{c.cancel();return}
            let data=prior+chunk
            guard let marker=data.range(of:Data("\r\n\r\n".utf8)) else{self.read(c,data);return}
            let lines=String(decoding:data[..<marker.lowerBound],as:UTF8.self).components(separatedBy:"\r\n")
            var h=[String:String]()
            for line in lines.dropFirst(){
                let pair=line.split(separator:":",maxSplits:1)
                if pair.count==2{h[pair[0].lowercased()]=pair[1].trimmingCharacters(in:.whitespaces)}
            }
            guard h["host"]==self.ip+":48627" else{self.reply(c,Data(),403);return}
            let reqParts=lines[0].split(separator:" ",maxSplits:2)
            let method=reqParts.first.map(String.init) ?? ""
            let rawPath=reqParts.count>=2 ? String(reqParts[1].split(separator:"?",maxSplits:1).first ?? "") : ""
            if method=="GET" && (rawPath=="/mic.png" || rawPath=="/favicon.ico") {
                if let file = Bundle.main.url(forResource:"mic",withExtension:"png"),
                   let png = try? Data(contentsOf:file) {
                    self.reply(c,png,200,"image/png")
                } else {self.reply(c,Data(),404)}
                return
            }
            if method=="GET" && (rawPath=="/" || rawPath=="/index.html"){self.reply(c,page,200,"text/html");return}
            guard method=="POST",rawPath=="/api",h["x-pair"]==self.key,
                  (h["origin"]==nil || h["origin"]==String(self.url.dropLast())),
                  let size=Int(h["content-length"] ?? ""),size>0,size<62000 else{self.reply(c,Data(),403);return}
            let body=data[marker.upperBound...]
            if body.count<size{self.read(c,data);return}
            guard let args=try? JSONDecoder().decode([String:String].self,from:Data(body.prefix(size))) else{self.reply(c,Data(),400);return}
            self.reply(c,self.action(args))
        }
    }
    func action(_ a:[String:String])->Data{
        let front=NSWorkspace.shared.frontmostApplication
        let target=front?.localizedName ?? ""
        let trusted=AXIsProcessTrusted()
        let bid=front?.bundleIdentifier ?? ""
        let ready=trusted && front != nil && !blocked.contains(bid) && target != "VoiceBridge" && target != "访达" && target != "Finder"
        let pid=front?.processIdentifier ?? 0
        let hint = !trusted ? "未开辅助功能 · 输入后在 Mac 按 ⌘V" : (ready ? "将粘贴到 "+target+" 当前输入框" : "当前窗口不支持自动粘贴 · 请按 ⌘V")
        if a["action"]=="status"{return json(["ready":ready,"message":hint,"target":target])}
        guard let id=a["id"],id.count<100 else{return json(["message":"请求无效"])}
        if let saved=recent[id]{return saved}
        guard a["target"]==target else{return json(["message":"Mac 当前窗口是「\(target)」，已同步，请再点一次"])}
        let minGap = a["action"]=="send" ? 0.15 : 0.45
        guard Date().timeIntervalSince(lastWrite)>minGap else{return json(["message":"操作太快，请稍等再试"])}
        var result:Data
        switch a["action"]{
        case "paste":
            guard let text=a["text"],!text.isEmpty,text.utf8.count<=48000 else{return json(["message":"请分段输入"])}
            let paste=NSPasteboard.general
            paste.clearContents()
            guard paste.setString(text,forType:.string) else{return json(["message":"剪贴板忙，请重试"])}
            token=""
            if ready && pid>0 {
                recipient=pid;token=UUID().uuidString;deadline=Date().addingTimeInterval(90)
                DispatchQueue.main.asyncAfter(deadline:.now()+0.04){
                    guard NSWorkspace.shared.frontmostApplication?.processIdentifier==pid else{return}
                    press(9,.maskCommand)
                }
            }
            result=json(["ok":true,"receipt":token,"message":ready ? "已粘贴到 "+target+"，请核对文字":"已复制到 Mac，请按 ⌘V 粘贴"])
        case "send":
            guard ready,pid>0,pid==recipient,Date()<deadline,!token.isEmpty,a["receipt"]==token else{return json(["message":"窗口已切换或操作超时，请在 Mac 确认发送"])}
            token="";press(36,[]);result=json(["ok":true,"message":"已按回车"])
        default:return json(["message":"无效操作"])
        }
        lastWrite=Date()
        if recent.count>80{recent.removeAll()}
        recent[id]=result
        return result
    }
}
let app=NSApplication.shared
let receiver=Receiver()
app.delegate=receiver
app.run()
