"""Exercise the installed GTK language selector and prompt clipboard on Xvfb."""

import os
from pathlib import Path
import runpy
import sys
import tempfile


def check(launcher):
    app_module = runpy.run_path(str(launcher), run_name="WakeHingeLanguageTest")
    gtk, gdk = app_module["Gtk"], app_module["Gdk"]
    app = app_module["WakeHinge"]()
    app.register(None)
    app.build_window()
    app.create_tray()
    try:
        assert app.language_selector.get_active_id() == "en"
        assert app.language_selector.is_sensitive()
        # Exercise an existing job without requesting a real system-wide sleep inhibitor.
        app.refresh = lambda: None
        app.render({"enabled": True, "protecting": True, "manualIndefinite": True, "jobs": [{"name": "Build"}]})
        expected_dir = Path(__file__).resolve().parents[3] / "internal/aiprompt"
        for language, button, state, success in (
            ("tr", "Yapay zekâ için istemi kopyala", "Süresiz koruma devrede", "Yapay zekâ istemi kopyalandı."),
            ("en", "Copy AI prompt", "Indefinite protection is active", "AI prompt copied."),
        ):
            app.language_selector.set_active_id(language)
            assert app_module["load_language"]() == language
            assert app.state_label.get_text() == state
            assert app.jobs.get_text() == "Build"
            assert app.prompt_button.get_label() == button
            app.prompt_button.clicked()
            assert app.message.get_text() == success
            expected = (expected_dir / f"ai-prompt-{language}.txt").read_text(encoding="utf-8")
            actual = gtk.Clipboard.get(gdk.SELECTION_CLIPBOARD).wait_for_text()
            assert actual == expected
        print("Verified GTK language switching, preference persistence and both packaged prompts on the clipboard.")
    finally:
        app.tray.set_visible(False)
        app.window.destroy()
        app.worker.shutdown()
        app.verifier.shutdown()


if __name__ == "__main__":
    with tempfile.TemporaryDirectory() as config:
        os.environ["XDG_CONFIG_HOME"] = config
        os.environ["LANGUAGE"] = "en"
        check(Path(sys.argv[1]))
