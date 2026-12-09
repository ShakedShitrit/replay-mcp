#pragma once

// JSON-RPC 2.0 dispatch. Everything here runs on the game thread: requests
// arrive via GameWrapper::Execute, jobs advance from the viewport tick hook.

class PipeConnection;

namespace rpc
{
enum Code : int
{
    kParseError = -32700,
    kInvalidRequest = -32600,
    kMethodNotFound = -32601,
    kInvalidParams = -32602,
    kInternal = -32603,
    kNotInReplay = 1,
    kBusy = 2,
    kTimeout = 3,
    kUnavailable = 4,
};
}

struct RpcError : std::runtime_error
{
    int code;
    RpcError(int c, const std::string& msg) : std::runtime_error(msg), code(c) {}
};

// Responder answers one request exactly once; copies share that state.
class Responder
{
public:
    Responder(std::weak_ptr<PipeConnection> conn, json id);
    void Ok(json result) const;
    void Fail(int code, const std::string& message) const;
    [[nodiscard]] bool Done() const { return state_->done; }

private:
    struct State
    {
        std::weak_ptr<PipeConnection> conn;
        json id;
        bool done = false;
    };
    void Send(json msg) const;
    std::shared_ptr<State> state_;
};

using Handler = std::function<void(const json& params, const Responder& reply)>;

// Job is long-running work (seek, wait, scan) advanced every frame.
class Job
{
public:
    virtual ~Job() = default;
    // Tick returns true once the job has finished and replied.
    virtual bool Tick(float real_dt) = 0;
    // Cancel must reply with an error.
    virtual void Cancel(const std::string& reason) = 0;
    // Exclusive jobs (scan) cannot run alongside other exclusive jobs.
    [[nodiscard]] virtual bool Exclusive() const { return false; }
};

class Dispatcher
{
public:
    void Register(const std::string& method, std::string summary, Handler handler);
    void Handle(const std::shared_ptr<PipeConnection>& conn, const std::string& line);
    void AddJob(std::unique_ptr<Job> job);
    void TickJobs(float real_dt);
    void CancelJobs(const std::string& reason);
    [[nodiscard]] bool HasExclusiveJob() const;
    [[nodiscard]] json Methods() const;

private:
    struct Entry
    {
        std::string summary;
        Handler handler;
    };
    std::map<std::string, Entry> handlers_;
    std::vector<std::unique_ptr<Job>> jobs_;
};
