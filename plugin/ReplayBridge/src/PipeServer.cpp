#include "pch.h"
#include "PipeServer.h"

#include <sddl.h>
#pragma comment(lib, "advapi32.lib")

namespace
{
constexpr DWORD kBufferSize = 64 * 1024;
constexpr size_t kMaxLine = 16 * 1024 * 1024;
constexpr DWORD kWriteTimeoutMs = 5000;

std::string LastError(const char* what)
{
    return std::format("{} failed: Win32 error {}", what, GetLastError());
}

// CurrentUserSddl builds a DACL granting full access to the current user and SYSTEM only.
std::wstring CurrentUserSddl()
{
    HANDLE token = nullptr;
    if (!OpenProcessToken(GetCurrentProcess(), TOKEN_QUERY, &token))
        return L"";
    DWORD size = 0;
    GetTokenInformation(token, TokenUser, nullptr, 0, &size);
    std::vector<BYTE> buf(size);
    std::wstring sddl;
    if (GetTokenInformation(token, TokenUser, buf.data(), size, &size))
    {
        LPWSTR sid = nullptr;
        if (ConvertSidToStringSidW(reinterpret_cast<TOKEN_USER*>(buf.data())->User.Sid, &sid))
        {
            sddl = std::format(L"D:P(A;;GA;;;{})(A;;GA;;;SY)", sid);
            LocalFree(sid);
        }
    }
    CloseHandle(token);
    return sddl;
}
} // namespace

PipeConnection::PipeConnection(HANDLE pipe, uint64_t id)
    : pipe_(pipe), write_event_(CreateEventW(nullptr, TRUE, FALSE, nullptr)), id_(id) {}

PipeConnection::~PipeConnection()
{
    Close();
    if (write_event_)
        CloseHandle(write_event_);
}

void PipeConnection::Close()
{
    if (open_.exchange(false))
    {
        CancelIoEx(pipe_, nullptr);
        DisconnectNamedPipe(pipe_);
        CloseHandle(pipe_);
    }
}

bool PipeConnection::Send(const std::string& line)
{
    std::lock_guard lock(write_mu_);
    if (!open_)
        return false;
    std::string data = line;
    data.push_back('\n');
    size_t offset = 0;
    while (offset < data.size())
    {
        OVERLAPPED ov{};
        ov.hEvent = write_event_;
        ResetEvent(write_event_);
        const auto chunk = static_cast<DWORD>(std::min<size_t>(data.size() - offset, kBufferSize));
        DWORD written = 0;
        if (!WriteFile(pipe_, data.data() + offset, chunk, &written, &ov))
        {
            if (GetLastError() != ERROR_IO_PENDING)
                return false;
            if (WaitForSingleObject(write_event_, kWriteTimeoutMs) != WAIT_OBJECT_0)
            {
                // A client that stops reading must not stall the game thread.
                CancelIoEx(pipe_, &ov);
                GetOverlappedResult(pipe_, &ov, &written, TRUE);
                return false;
            }
            if (!GetOverlappedResult(pipe_, &ov, &written, FALSE))
                return false;
        }
        offset += written;
    }
    return true;
}

PipeServer::PipeServer(std::wstring name, LineHandler on_line, Logger log)
    : name_(std::move(name)), on_line_(std::move(on_line)), log_(std::move(log)) {}

PipeServer::~PipeServer()
{
    Stop();
}

bool PipeServer::Start()
{
    const auto sddl = CurrentUserSddl();
    if (sddl.empty() ||
        !ConvertStringSecurityDescriptorToSecurityDescriptorW(sddl.c_str(), SDDL_REVISION_1, &security_, nullptr))
    {
        log_(LastError("building pipe security descriptor"));
        return false;
    }
    stop_event_ = CreateEventW(nullptr, TRUE, FALSE, nullptr);
    accept_thread_ = std::thread([this] { AcceptLoop(); });
    return true;
}

void PipeServer::Stop()
{
    if (!stop_event_)
        return;
    SetEvent(stop_event_);
    if (accept_thread_.joinable())
        accept_thread_.join();
    {
        std::lock_guard lock(mu_);
        for (auto& weak : conns_)
            if (auto c = weak.lock())
                c->Close();
    }
    ReapReaders(true);
    CloseHandle(stop_event_);
    stop_event_ = nullptr;
    if (security_)
    {
        LocalFree(security_);
        security_ = nullptr;
    }
}

HANDLE PipeServer::CreateInstance(bool first)
{
    SECURITY_ATTRIBUTES sa{sizeof(sa), security_, FALSE};
    DWORD open_mode = PIPE_ACCESS_DUPLEX | FILE_FLAG_OVERLAPPED;
    if (first)
        open_mode |= FILE_FLAG_FIRST_PIPE_INSTANCE; // fail if another process already owns this name
    return CreateNamedPipeW(name_.c_str(), open_mode,
                            PIPE_TYPE_BYTE | PIPE_READMODE_BYTE | PIPE_WAIT | PIPE_REJECT_REMOTE_CLIENTS,
                            PIPE_UNLIMITED_INSTANCES, kBufferSize, kBufferSize, 0, &sa);
}

void PipeServer::AcceptLoop()
{
    HANDLE connect_event = CreateEventW(nullptr, TRUE, FALSE, nullptr);
    while (WaitForSingleObject(stop_event_, 0) == WAIT_TIMEOUT)
    {
        HANDLE pipe = CreateInstance(!first_instance_created_);
        if (pipe == INVALID_HANDLE_VALUE)
        {
            log_(LastError("CreateNamedPipe") + " (is another ReplayBridge running?)");
            break;
        }
        first_instance_created_ = true;

        OVERLAPPED ov{};
        ov.hEvent = connect_event;
        ResetEvent(connect_event);
        bool connected = ConnectNamedPipe(pipe, &ov) != 0;
        if (!connected)
        {
            switch (GetLastError())
            {
            case ERROR_PIPE_CONNECTED:
                connected = true;
                break;
            case ERROR_IO_PENDING: {
                HANDLE waits[2] = {stop_event_, connect_event};
                if (WaitForMultipleObjects(2, waits, FALSE, INFINITE) == WAIT_OBJECT_0 + 1)
                {
                    DWORD ignored = 0;
                    connected = GetOverlappedResult(pipe, &ov, &ignored, FALSE) != 0;
                }
                else
                {
                    CancelIoEx(pipe, &ov);
                    DWORD ignored = 0;
                    GetOverlappedResult(pipe, &ov, &ignored, TRUE);
                }
                break;
            }
            default:
                break;
            }
        }
        if (!connected)
        {
            CloseHandle(pipe);
            continue;
        }

        std::lock_guard lock(mu_);
        auto conn = std::make_shared<PipeConnection>(pipe, next_id_++);
        conns_.push_back(conn);
        auto done = std::make_shared<std::atomic<bool>>(false);
        readers_.push_back({std::thread([this, conn, done] { ReadLoop(conn, done); }), done});
        std::erase_if(conns_, [](const auto& w) { return w.expired(); });
        log_(std::format("client {} connected", conn->Id()));
    }
    CloseHandle(connect_event);
}

void PipeServer::ReadLoop(std::shared_ptr<PipeConnection> conn, std::shared_ptr<std::atomic<bool>> done)
{
    HANDLE read_event = CreateEventW(nullptr, TRUE, FALSE, nullptr);
    std::string pending;
    std::vector<char> buf(kBufferSize);
    while (conn->IsOpen())
    {
        OVERLAPPED ov{};
        ov.hEvent = read_event;
        ResetEvent(read_event);
        DWORD n = 0;
        if (!ReadFile(conn->Handle(), buf.data(), static_cast<DWORD>(buf.size()), &n, &ov))
        {
            if (GetLastError() != ERROR_IO_PENDING)
                break;
            HANDLE waits[2] = {stop_event_, read_event};
            if (WaitForMultipleObjects(2, waits, FALSE, INFINITE) != WAIT_OBJECT_0 + 1)
            {
                CancelIoEx(conn->Handle(), &ov);
                GetOverlappedResult(conn->Handle(), &ov, &n, TRUE);
                break;
            }
            if (!GetOverlappedResult(conn->Handle(), &ov, &n, FALSE))
                break;
        }
        if (n == 0)
            continue;
        pending.append(buf.data(), n);
        size_t nl;
        while ((nl = pending.find('\n')) != std::string::npos)
        {
            std::string line = pending.substr(0, nl);
            pending.erase(0, nl + 1);
            if (!line.empty() && line.back() == '\r')
                line.pop_back();
            if (!line.empty())
                on_line_(conn, std::move(line));
        }
        if (pending.size() > kMaxLine)
        {
            log_(std::format("client {} sent an oversized message; disconnecting", conn->Id()));
            break;
        }
    }
    CloseHandle(read_event);
    log_(std::format("client {} disconnected", conn->Id()));
    conn->Close();
    *done = true;
}

void PipeServer::ReapReaders(bool all)
{
    std::vector<Reader> finished;
    {
        std::lock_guard lock(mu_);
        auto it = std::partition(readers_.begin(), readers_.end(), [all](const Reader& r) { return !all && !*r.done; });
        std::move(it, readers_.end(), std::back_inserter(finished));
        readers_.erase(it, readers_.end());
    }
    for (auto& r : finished)
        if (r.thread.joinable())
            r.thread.join();
}

void PipeServer::Broadcast(const std::string& line)
{
    std::vector<std::shared_ptr<PipeConnection>> targets;
    {
        std::lock_guard lock(mu_);
        for (auto& weak : conns_)
            if (auto c = weak.lock(); c && c->IsOpen())
                targets.push_back(c);
    }
    for (auto& c : targets)
        c->Send(line);
    ReapReaders(false);
}

size_t PipeServer::ClientCount()
{
    std::lock_guard lock(mu_);
    return std::ranges::count_if(conns_, [](const auto& w) {
        auto c = w.lock();
        return c && c->IsOpen();
    });
}
