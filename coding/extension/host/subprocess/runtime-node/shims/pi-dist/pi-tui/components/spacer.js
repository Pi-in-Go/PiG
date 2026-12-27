/**
 * Spacer component that renders empty lines
 */
export class Spacer {
    lines;
    constructor(lines = 1) {
        this.lines = lines;
    }
    setLines(lines) {
        this.lines = lines;
    }
    invalidate() {
        // No cached state to invalidate currently
    }
    cached = [];
    render(_width) {
        // As many rows as the loop this replaced pushed: none for zero, negative or NaN, rounded up otherwise.
        const count = this.lines > 0 ? Math.ceil(this.lines) : 0;
        // One array across frames, so the parent sees an unchanged child by identity.
        if (this.cached.length !== count)
            this.cached = new Array(count).fill("");
        return this.cached;
    }
}
//# sourceMappingURL=spacer.js.map