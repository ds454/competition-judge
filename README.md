# Competition Judge

Watches MongoDB for new competitions, schedules their state transitions, and judges the competition when it finishes.

## State Transitions
Competitions need to switch state at specific times, and we can do better than lazily updating states on competition read. 