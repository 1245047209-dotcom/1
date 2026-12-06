using System;
using System.Collections.Generic;
using System.Diagnostics;
using System.Drawing;
using System.IO;
using System.Runtime.InteropServices;
using System.Text;
using System.Threading;
using System.Web.Script.Serialization;
using System.Windows.Forms;
using Microsoft.Web.WebView2.Core;
using Microsoft.Web.WebView2.WinForms;
using Microsoft.Win32;

internal static class Program
{
    [STAThread]
    private static int Main(string[] args)
    {
        EnableDpiAwareness();

        int backendPid = 0;
        string font = "system";
        bool? darkArg = null;
        bool glass = true;
        bool keepWarm = false;

        for (int i = 0; i < args.Length; i++)
        {
            string a = args[i];
            if (a == "--backend-pid" && i + 1 < args.Length)
            {
                int parsed;
                if (int.TryParse(args[++i], out parsed) && parsed > 0) backendPid = parsed;
            }
            else if (a == "--font" && i + 1 < args.Length)
            {
                font = args[++i];
            }
            else if (a == "--dark")
            {
                darkArg = true;
            }
            else if (a == "--light")
            {
                darkArg = false;
            }
            else if (a == "--glass-off")
            {
                glass = false;
            }
            else if (a == "--keep-warm")
            {
                keepWarm = true;
            }
        }

        bool startDark = darkArg.HasValue ? darkArg.Value : IsWindowsDarkMode();

        Application.EnableVisualStyles();
        Application.SetCompatibleTextRenderingDefault(false);

        using (NexusWebViewForm form = new NexusWebViewForm(backendPid, startDark, glass, font, keepWarm))
        {
            Application.Run(form);
        }
        return 0;
    }

    private static void EnableDpiAwareness()
    {
        try
        {
            if (NativeMethods.SetProcessDpiAwarenessContext(new IntPtr(-4))) return;
        }
        catch { }
        try
        {
            NativeMethods.SetProcessDPIAware();
        }
        catch { }
    }

    internal static bool IsWindowsDarkMode()
    {
        try
        {
            object val = Registry.GetValue(
                @"HKEY_CURRENT_USER\Software\Microsoft\Windows\CurrentVersion\Themes\Personalize",
                "AppsUseLightTheme",
                1);
            if (val is int) return ((int)val) == 0;
        }
        catch { }
        return false;
    }
}

internal static class NativeMethods
{
    internal const int WM_NCHITTEST = 0x0084;
    internal const int WM_NCLBUTTONDOWN = 0x00A1;
    internal const int WM_SYSCOMMAND = 0x0112;
    internal const int WM_NCDESTROY = 0x0082;
    internal const int WM_GETMINMAXINFO = 0x0024;
    internal const int HTCAPTION = 2;
    internal const int HTLEFT = 10;
    internal const int HTRIGHT = 11;
    internal const int HTTOP = 12;
    internal const int HTTOPLEFT = 13;
    internal const int HTTOPRIGHT = 14;
    internal const int HTBOTTOM = 15;
    internal const int HTBOTTOMLEFT = 16;
    internal const int HTBOTTOMRIGHT = 17;
    internal const int SC_CLOSE = 0xF060;
    internal const int DWMWA_USE_IMMERSIVE_DARK_MODE = 20;
    internal const int DWMWA_WINDOW_CORNER_PREFERENCE = 33;
    internal const int DWMWCP_ROUND = 2;

    [StructLayout(LayoutKind.Sequential)]
    internal struct POINT
    {
        public int x;
        public int y;
    }

    [StructLayout(LayoutKind.Sequential)]
    internal struct MINMAXINFO
    {
        public POINT ptReserved;
        public POINT ptMaxSize;
        public POINT ptMaxPosition;
        public POINT ptMinTrackSize;
        public POINT ptMaxTrackSize;
    }

    [DllImport("user32.dll")]
    internal static extern bool SetProcessDpiAwarenessContext(IntPtr value);

    [DllImport("user32.dll")]
    internal static extern bool SetProcessDPIAware();

    [DllImport("user32.dll")]
    internal static extern bool ReleaseCapture();

    [DllImport("user32.dll")]
    internal static extern IntPtr SendMessage(IntPtr hWnd, int msg, IntPtr wParam, IntPtr lParam);

    [DllImport("user32.dll", CharSet = CharSet.Unicode)]
    internal static extern uint RegisterWindowMessage(string lpString);

    [DllImport("user32.dll", CharSet = CharSet.Unicode)]
    internal static extern bool SetProp(IntPtr hWnd, string lpString, IntPtr hData);

    [DllImport("user32.dll", CharSet = CharSet.Unicode)]
    internal static extern IntPtr RemoveProp(IntPtr hWnd, string lpString);

    [DllImport("dwmapi.dll")]
    internal static extern int DwmSetWindowAttribute(IntPtr hwnd, int attr, ref int attrValue, int attrSize);
}

internal sealed class NexusWebViewForm : Form
{
    private const string WarmWindowProperty = "NexusBatteryCenter.WarmUI";
    private const string WarmActivationMessage = "NexusBatteryCenter.ActivateWarmUI";

    private readonly int backendPid;
    private readonly bool startDark;
    private readonly bool startGlass;
    private readonly string startFont;
    private readonly bool keepWarm;
    private readonly object writeLock = new object();
    private readonly StreamReader stdinReader = new StreamReader(Console.OpenStandardInput(), new UTF8Encoding(false));
    private readonly StreamWriter stdoutWriter = new StreamWriter(Console.OpenStandardOutput(), new UTF8Encoding(false));
    private readonly JavaScriptSerializer serializer = new JavaScriptSerializer();
    private readonly Queue<string> pendingToWeb = new Queue<string>();
    private readonly WebView2 webView;
    private readonly System.Windows.Forms.Timer warmIdleTimer;

    private uint warmActivationMsg;
    private bool webReady;
    private bool closing;
    private bool warmHidden;
    private bool readySent;
    private bool currentDark;

    internal NexusWebViewForm(int backendPid, bool startDark, bool startGlass, string startFont, bool keepWarm)
    {
        this.backendPid = backendPid;
        this.startDark = startDark;
        this.startGlass = startGlass;
        this.startFont = startFont ?? "system";
        this.keepWarm = keepWarm;
        this.currentDark = startDark;
        this.serializer.MaxJsonLength = 16 * 1024 * 1024;

        Text = "Nexus 外设电量中心";
        FormBorderStyle = FormBorderStyle.None;
        StartPosition = FormStartPosition.CenterScreen;
        Size = new Size(444, 628);
        MinimumSize = new Size(412, 460);
        Padding = new Padding(3);
        BackColor = startDark ? Color.FromArgb(11, 16, 27) : Color.FromArgb(238, 242, 248);

        string appRoot = Path.GetFullPath(Path.Combine(AppDomain.CurrentDomain.BaseDirectory, ".."));
        string iconPath = Path.Combine(appRoot, "assets", "nexus.ico");
        if (File.Exists(iconPath))
        {
            try { Icon = new Icon(iconPath); }
            catch { }
        }

        webView = new WebView2();
        ((System.ComponentModel.ISupportInitialize)(webView)).BeginInit();
        webView.Dock = DockStyle.Fill;
        webView.DefaultBackgroundColor = BackColor;
        Controls.Add(webView);
        ((System.ComponentModel.ISupportInitialize)(webView)).EndInit();

        if (keepWarm)
        {
            warmActivationMsg = NativeMethods.RegisterWindowMessage(WarmActivationMessage);
            warmIdleTimer = new System.Windows.Forms.Timer();
            warmIdleTimer.Interval = 180000;
            warmIdleTimer.Tick += delegate
            {
                if (warmHidden) ShutdownNow();
            };
        }

        Shown += delegate
        {
            ApplyWindowChrome(startDark);
            if (!readySent)
            {
                readySent = true;
                if (keepWarm)
                {
                    NativeMethods.SetProp(Handle, WarmWindowProperty, new IntPtr(1));
                }
                EmitReady();
                StartStdinReader();
                StartBackendWatchdog();
            }
            InitWebView(appRoot);
        };

        FormClosing += delegate(object sender, FormClosingEventArgs e)
        {
            if (keepWarm && !closing && e.CloseReason == CloseReason.UserClosing)
            {
                e.Cancel = true;
                HideWarm();
                return;
            }
            closing = true;
            EmitClose();
        };
    }

    protected override CreateParams CreateParams
    {
        get
        {
            CreateParams cp = base.CreateParams;
            // Enable taskbar minimize/restore and system menu animations without native caption
            cp.Style |= 0x00020000; // WS_MINIMIZEBOX
            cp.Style |= 0x00010000; // WS_MAXIMIZEBOX
            cp.Style |= 0x00080000; // WS_SYSMENU
            cp.Style |= 0x00040000; // WS_THICKFRAME
            return cp;
        }
    }

    private void ApplyWindowChrome(bool dark)
    {
        currentDark = dark;
        try
        {
            int pref = NativeMethods.DWMWCP_ROUND;
            NativeMethods.DwmSetWindowAttribute(Handle, NativeMethods.DWMWA_WINDOW_CORNER_PREFERENCE, ref pref, sizeof(int));
            int darkVal = dark ? 1 : 0;
            NativeMethods.DwmSetWindowAttribute(Handle, NativeMethods.DWMWA_USE_IMMERSIVE_DARK_MODE, ref darkVal, sizeof(int));
        }
        catch { }
    }

    private async void InitWebView(string appRoot)
    {
        try
        {
            string localAppData = Environment.GetFolderPath(Environment.SpecialFolder.LocalApplicationData);
            // Keep shared-runtime browser cache separate from v74.6's fixed
            // runtime profile, which may have been created by a newer browser.
            string userData = Path.Combine(localAppData, "NexusBatteryCenter", "WebView2Shared");
            Directory.CreateDirectory(userData);

            // Prefer the shared Evergreen runtime. Older v74.6 installations may
            // still carry a Fixed Version runtime, which is only a fallback.
            string fixedRuntime = Path.Combine(appRoot, "runtime", "WebView2");
            bool hasFixedRuntime = File.Exists(Path.Combine(fixedRuntime, "msedgewebview2.exe"));
            CoreWebView2Environment env = null;
            try
            {
                env = await CoreWebView2Environment.CreateAsync(null, userData);
            }
            catch (Exception systemRuntimeError)
            {
                if (!hasFixedRuntime) throw;
                try { Console.Error.WriteLine("[NexusWebView] Shared runtime unavailable, using legacy fixed runtime: " + systemRuntimeError.Message); } catch { }
            }
            if (env == null)
            {
                string legacyUserData = Path.Combine(localAppData, "NexusBatteryCenter", "WebView2");
                Directory.CreateDirectory(legacyUserData);
                env = await CoreWebView2Environment.CreateAsync(fixedRuntime, legacyUserData);
            }
            if (IsDisposed || Disposing) return;
            if (!IsHandleCreated) CreateHandle();
            if (!webView.IsHandleCreated) webView.CreateControl();
            IntPtr ensureHandle = webView.Handle;
            await webView.EnsureCoreWebView2Async(env);

            CoreWebView2 core = webView.CoreWebView2;
            core.Settings.AreDefaultContextMenusEnabled = false;
            core.Settings.AreDevToolsEnabled = false;
            core.Settings.IsStatusBarEnabled = false;
            core.Settings.IsZoomControlEnabled = false;

            string webDist = Path.Combine(appRoot, "web_frontend", "dist");
            string assetsDir = Path.Combine(appRoot, "assets");
            core.SetVirtualHostNameToFolderMapping("app.nexus.local", webDist, CoreWebView2HostResourceAccessKind.Allow);
            if (Directory.Exists(assetsDir))
            {
                core.SetVirtualHostNameToFolderMapping("assets.nexus.local", assetsDir, CoreWebView2HostResourceAccessKind.Allow);
            }

            core.WebMessageReceived += OnWebMessageReceived;

            string url = string.Format(
                "https://app.nexus.local/index.html?theme={0}&glass={1}&font={2}",
                startDark ? "dark" : "light",
                startGlass ? "1" : "0",
                Uri.EscapeDataString(startFont));
            core.Navigate(url);
        }
        catch (Exception ex)
        {
            try { Console.Error.WriteLine("[NexusWebView] InitWebView failed: " + ex); } catch { }
            ShutdownNow();
        }
    }

    private void OnWebMessageReceived(object sender, CoreWebView2WebMessageReceivedEventArgs e)
    {
        string raw = null;
        try
        {
            raw = e.TryGetWebMessageAsString();
        }
        catch
        {
            raw = e.WebMessageAsJson;
        }
        if (string.IsNullOrEmpty(raw)) return;

        Dictionary<string, object> msg = null;
        try
        {
            msg = serializer.Deserialize<Dictionary<string, object>>(raw);
        }
        catch
        {
            return;
        }
        if (msg == null || !msg.ContainsKey("action")) return;

        string action = Convert.ToString(msg["action"]);
        if (action == "webReady")
        {
            webReady = true;
            FlushPendingToWeb();
            WriteLine("{\"action\":\"webReady\"}");
            return;
        }
        if (action == "windowDrag")
        {
            NativeMethods.ReleaseCapture();
            NativeMethods.SendMessage(Handle, NativeMethods.WM_NCLBUTTONDOWN, new IntPtr(NativeMethods.HTCAPTION), IntPtr.Zero);
            return;
        }
        if (action == "windowMinimize")
        {
            WindowState = FormWindowState.Minimized;
            return;
        }
        if (action == "windowMaximize")
        {
            WindowState = WindowState == FormWindowState.Maximized ? FormWindowState.Normal : FormWindowState.Maximized;
            return;
        }
        if (action == "windowClose")
        {
            if (keepWarm) HideWarm();
            else ShutdownNow();
            return;
        }
        if (action == "windowQuit")
        {
            ShutdownNow();
            return;
        }
        if (action == "themeSync")
        {
            bool isDark = msg.ContainsKey("dark") && Convert.ToBoolean(msg["dark"]);
            if (isDark != currentDark)
            {
                ApplyWindowChrome(isDark);
                Color bg = isDark ? Color.FromArgb(11, 16, 27) : Color.FromArgb(238, 242, 248);
                BackColor = bg;
                webView.DefaultBackgroundColor = bg;
            }
            return;
        }

        // Forward all Nexus actions directly to Python stdin reader
        WriteLine(raw);
    }

    private void FlushPendingToWeb()
    {
        if (!webReady || webView.CoreWebView2 == null) return;
        while (pendingToWeb.Count > 0)
        {
            string json = pendingToWeb.Dequeue();
            try
            {
                webView.CoreWebView2.PostWebMessageAsJson(json);
            }
            catch { }
        }
    }

    private void ForwardToWeb(string json)
    {
        if (closing) return;
        if (!webReady || webView.CoreWebView2 == null)
        {
            if (pendingToWeb.Count > 128) pendingToWeb.Dequeue();
            pendingToWeb.Enqueue(json);
            return;
        }
        try
        {
            webView.CoreWebView2.PostWebMessageAsJson(json);
        }
        catch { }
    }

    private void StartStdinReader()
    {
        Thread t = new Thread(delegate()
        {
            try
            {
                string line;
                while ((line = stdinReader.ReadLine()) != null)
                {
                    if (string.IsNullOrWhiteSpace(line)) continue;
                    string captured = line;
                    if (!closing && IsHandleCreated && !IsDisposed)
                    {
                        BeginInvoke((Action)delegate { HandleBackendLine(captured); });
                    }
                }
            }
            catch { }
            try
            {
                if (!closing && IsHandleCreated && !IsDisposed)
                {
                    BeginInvoke((Action)delegate { ShutdownNow(); });
                }
            }
            catch { }
        });
        t.IsBackground = true;
        t.Name = "stdin-reader";
        t.Start();
    }

    private void HandleBackendLine(string line)
    {
        if (closing) return;
        Dictionary<string, object> msg = null;
        try
        {
            msg = serializer.Deserialize<Dictionary<string, object>>(line);
        }
        catch
        {
            return;
        }
        if (msg == null) return;

        string type = msg.ContainsKey("type") ? Convert.ToString(msg["type"]) : "";
        if (type == "close")
        {
            ShutdownNow();
            return;
        }
        if (type == "show")
        {
            ShowWarm();
            return;
        }
        ForwardToWeb(line);
    }

    private void StartBackendWatchdog()
    {
        if (backendPid <= 0) return;
        Thread t = new Thread(delegate()
        {
            try
            {
                Process parent = Process.GetProcessById(backendPid);
                parent.WaitForExit();
            }
            catch { }
            try
            {
                if (!closing && IsHandleCreated)
                {
                    BeginInvoke((Action)delegate { ShutdownNow(); });
                }
            }
            catch { }
        });
        t.IsBackground = true;
        t.Name = "backend-watchdog";
        t.Start();
    }

    private void HideWarm()
    {
        if (closing || warmHidden) return;
        warmHidden = true;
        Hide();
        if (warmIdleTimer != null) warmIdleTimer.Start();
        WriteLine("{\"action\":\"hidden\"}");
    }

    private void ShowWarm()
    {
        if (closing) return;
        bool wasHidden = warmHidden;
        if (wasHidden)
        {
            if (warmIdleTimer != null) warmIdleTimer.Stop();
            warmHidden = false;
            Show();
        }
        if (WindowState == FormWindowState.Minimized)
        {
            WindowState = FormWindowState.Normal;
        }
        Activate();
        if (wasHidden)
        {
            WriteLine("{\"action\":\"shown\"}");
        }
    }

    private void ShutdownNow()
    {
        if (closing) return;
        closing = true;
        if (warmIdleTimer != null) warmIdleTimer.Stop();
        EmitClose();
        try { Close(); }
        catch { }
        try { Application.Exit(); }
        catch { }
    }

    private void EmitReady()
    {
        WriteLine(string.Format("{{\"action\":\"ready\",\"hwnd\":{0}}}", Handle.ToInt64()));
    }

    private void EmitClose()
    {
        WriteLine("{\"action\":\"close\"}");
    }

    private void WriteLine(string line)
    {
        lock (writeLock)
        {
            try
            {
                stdoutWriter.WriteLine(line);
                stdoutWriter.Flush();
            }
            catch { }
        }
    }

    protected override void WndProc(ref Message m)
    {
        if (warmActivationMsg != 0 && m.Msg == (int)warmActivationMsg)
        {
            ShowWarm();
            m.Result = IntPtr.Zero;
            return;
        }
        if (m.Msg == NativeMethods.WM_NCDESTROY && keepWarm)
        {
            NativeMethods.RemoveProp(Handle, WarmWindowProperty);
        }
        else if (m.Msg == NativeMethods.WM_SYSCOMMAND && keepWarm && (m.WParam.ToInt64() & 0xFFF0) == NativeMethods.SC_CLOSE)
        {
            HideWarm();
            m.Result = IntPtr.Zero;
            return;
        }
        else if (m.Msg == NativeMethods.WM_GETMINMAXINFO)
        {
            NativeMethods.MINMAXINFO mmi = (NativeMethods.MINMAXINFO)Marshal.PtrToStructure(m.LParam, typeof(NativeMethods.MINMAXINFO));
            Screen screen = Screen.FromHandle(Handle);
            Rectangle work = screen.WorkingArea;
            Rectangle bounds = screen.Bounds;
            mmi.ptMaxPosition.x = work.Left - bounds.Left;
            mmi.ptMaxPosition.y = work.Top - bounds.Top;
            mmi.ptMaxSize.x = work.Width;
            mmi.ptMaxSize.y = work.Height;
            Marshal.StructureToPtr(mmi, m.LParam, true);
            m.Result = IntPtr.Zero;
            return;
        }
        else if (m.Msg == NativeMethods.WM_NCHITTEST && WindowState == FormWindowState.Normal)
        {
            base.WndProc(ref m);
            int x = unchecked((short)(m.LParam.ToInt64() & 0xFFFF));
            int y = unchecked((short)((m.LParam.ToInt64() >> 16) & 0xFFFF));
            Point pt = PointToClient(new Point(x, y));
            const int grip = 4;
            bool left = pt.X < grip;
            bool right = pt.X >= ClientSize.Width - grip;
            bool top = pt.Y < grip;
            bool bottom = pt.Y >= ClientSize.Height - grip;
            if (top && left) m.Result = new IntPtr(NativeMethods.HTTOPLEFT);
            else if (top && right) m.Result = new IntPtr(NativeMethods.HTTOPRIGHT);
            else if (bottom && left) m.Result = new IntPtr(NativeMethods.HTBOTTOMLEFT);
            else if (bottom && right) m.Result = new IntPtr(NativeMethods.HTBOTTOMRIGHT);
            else if (left) m.Result = new IntPtr(NativeMethods.HTLEFT);
            else if (right) m.Result = new IntPtr(NativeMethods.HTRIGHT);
            else if (top) m.Result = new IntPtr(NativeMethods.HTTOP);
            else if (bottom) m.Result = new IntPtr(NativeMethods.HTBOTTOM);
            return;
        }
        base.WndProc(ref m);
    }
}
