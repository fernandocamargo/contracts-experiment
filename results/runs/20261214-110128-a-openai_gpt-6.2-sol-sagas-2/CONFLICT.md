# Send a replacement item — R26 deadline conflict

R26 in `checkout/TEAM-RULES.md` says every saga call gets the time remaining on the single saga deadline, not a new timeout. The feature sets that deadline to five seconds but also says, “Give each attempt 2000 ms.”

At the start of the saga, a call can have nearly five seconds left. Enforcing the two-second attempt limit would cut that call short before the shared deadline, imposing a separate timeout. Capping the attempt at the lesser of two seconds and the remaining time still imposes that separate timeout whenever more than two seconds remain.

Minimum change: replace “Give each attempt 2000 ms” with “Each attempt uses the time remaining on the shared five-second saga deadline.”
