#pragma once

#include "Dispatcher.h"

// WaitJob re-checks a condition every frame and replies once it yields a value.
// The check may throw RpcError to fail early. Timeouts count real (wall) seconds.
class WaitJob final : public Job
{
public:
    using Check = std::function<std::optional<json>(float elapsed)>;

    WaitJob(Responder reply, Check check, float timeout_s, std::string timeout_msg)
        : reply_(std::move(reply)), check_(std::move(check)), timeout_(timeout_s), timeout_msg_(std::move(timeout_msg)) {}

    bool Tick(float real_dt) override
    {
        elapsed_ += real_dt;
        try
        {
            if (auto v = check_(elapsed_))
            {
                reply_.Ok(std::move(*v));
                return true;
            }
        }
        catch (const RpcError& e)
        {
            // Seeks and loads briefly tear down the replay's game event; keep waiting
            // through that (the timeout still bounds it). Other errors are final.
            if (e.code != rpc::kNotInReplay)
            {
                reply_.Fail(e.code, e.what());
                return true;
            }
        }
        if (elapsed_ > timeout_)
        {
            reply_.Fail(rpc::kTimeout, timeout_msg_);
            return true;
        }
        return false;
    }

    void Cancel(const std::string& reason) override { reply_.Fail(rpc::kUnavailable, reason); }

private:
    Responder reply_;
    Check check_;
    float timeout_;
    float elapsed_ = 0;
    std::string timeout_msg_;
};
