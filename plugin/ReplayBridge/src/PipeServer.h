#pragma once

// Named-pipe server speaking newline-delimited messages. Each client gets a
// reader thread; lines are handed to a callback on that thread. Sending is
// thread-safe. Only the current Windows user (and SYSTEM) may connect.

class PipeConnection
{
public:
    PipeConnection(HANDLE pipe, uint64_t id);
    ~PipeConnection();
    PipeConnection(const PipeConnection&) = delete;
    PipeConnection& operator=(const PipeConnection&) = delete;

    // Send writes one line (a trailing newline is added). Returns false if the client is gone.
    bool Send(const std::string& line);
    void Close();
    [[nodiscard]] bool IsOpen() const { return open_; }
    [[nodiscard]] uint64_t Id() const { return id_; }
    [[nodiscard]] HANDLE Handle() const { return pipe_; }

private:
    HANDLE pipe_;
    HANDLE write_event_;
    uint64_t id_;
    std::mutex write_mu_;
    std::atomic<bool> open_{true};
};

class PipeServer
{
public:
    using LineHandler = std::function<void(const std::shared_ptr<PipeConnection>&, std::string line)>;
    using Logger = std::function<void(const std::string&)>;

    PipeServer(std::wstring name, LineHandler on_line, Logger log);
    ~PipeServer();

    bool Start();
    void Stop();
    void Broadcast(const std::string& line);
    [[nodiscard]] size_t ClientCount();

private:
    struct Reader
    {
        std::thread thread;
        std::shared_ptr<std::atomic<bool>> done;
    };

    HANDLE CreateInstance(bool first);
    void AcceptLoop();
    void ReadLoop(std::shared_ptr<PipeConnection> conn, std::shared_ptr<std::atomic<bool>> done);
    void ReapReaders(bool all);

    std::wstring name_;
    LineHandler on_line_;
    Logger log_;
    HANDLE stop_event_ = nullptr;
    PSECURITY_DESCRIPTOR security_ = nullptr;
    std::thread accept_thread_;
    std::mutex mu_;
    std::vector<Reader> readers_;
    std::vector<std::weak_ptr<PipeConnection>> conns_;
    uint64_t next_id_ = 1;
    bool first_instance_created_ = false;
};
