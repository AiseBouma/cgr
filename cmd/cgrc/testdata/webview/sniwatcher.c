/* For TestWebview: a StatusNotifierWatcher and a notification service on a private session bus, which act as the
   desktop: it reads the item that registers (its title, icon, tool tip and menu), clicks it and its first menu
   item, and prints what it saw. Build: cc sniwatcher.c $(pkg-config --cflags --libs gio-2.0) */
#include <gio/gio.h>
#include <stdio.h>
#include <string.h>

static GDBusConnection *bus;
static GMainLoop *loop;

static void print_layout(GVariant *l, int depth) {
    gint32 id;
    GVariant *props, *children;
    g_variant_get(l, "(i@a{sv}@av)", &id, &props, &children);
    const gchar *label = NULL, *type = NULL;
    g_variant_lookup(props, "label", "&s", &label);
    g_variant_lookup(props, "type", "&s", &type);
    gboolean enabled = TRUE;
    g_variant_lookup(props, "enabled", "b", &enabled);
    if (id) printf("menu %*s%s%s\n", depth * 2, "", type ? "----" : label ? label : "?", enabled ? "" : " (disabled)");
    for (gsize i = 0; i < g_variant_n_children(children); i++) {
        GVariant *v = g_variant_get_child_value(children, i), *c = g_variant_get_variant(v);
        print_layout(c, depth + 1);
        g_variant_unref(c);
        g_variant_unref(v);
    }
    g_variant_unref(props);
    g_variant_unref(children);
}
static int first_action(GVariant *l) {   /* the first item with a label and without children */
    gint32 id;
    GVariant *props, *children;
    g_variant_get(l, "(i@a{sv}@av)", &id, &props, &children);
    int r = 0;
    if (id && g_variant_n_children(children) == 0 && g_variant_lookup(props, "label", "&s", NULL)) r = id;
    for (gsize i = 0; !r && i < g_variant_n_children(children); i++) {
        GVariant *v = g_variant_get_child_value(children, i), *c = g_variant_get_variant(v);
        r = first_action(c);
        g_variant_unref(c);
        g_variant_unref(v);
    }
    g_variant_unref(props);
    g_variant_unref(children);
    return r;
}
static GVariant *prop(const char *who, const char *path, const char *name) {
    GVariant *r = g_dbus_connection_call_sync(bus, who, path, "org.freedesktop.DBus.Properties", "Get",
        g_variant_new("(ss)", "org.kde.StatusNotifierItem", name), NULL, 0, 2000, NULL, NULL);
    if (!r) return NULL;
    GVariant *v;
    g_variant_get(r, "(v)", &v);
    g_variant_unref(r);
    return v;
}
static gboolean inspect(gpointer p) {
    char **wp = (char **)p;
    const char *who = wp[0], *path = wp[1];
    GVariant *v = prop(who, path, "Title");
    printf("title %s\n", v ? g_variant_get_string(v, NULL) : "?");
    if (v) g_variant_unref(v);
    v = prop(who, path, "Status");
    printf("status %s\n", v ? g_variant_get_string(v, NULL) : "?");
    if (v) g_variant_unref(v);
    v = prop(who, path, "IconPixmap");
    if (v && g_variant_n_children(v) > 0) {
        gint32 w, h;
        GVariant *data;
        g_variant_get_child(v, 0, "(ii@ay)", &w, &h, &data);
        printf("icon %dx%d %zu bytes\n", w, h, g_variant_get_size(data));
        g_variant_unref(data);
    } else printf("icon none\n");
    if (v) g_variant_unref(v);
    v = prop(who, path, "Menu");
    const char *menu = v ? g_variant_get_string(v, NULL) : "/";
    GVariant *r = g_dbus_connection_call_sync(bus, who, menu, "com.canonical.dbusmenu", "GetLayout",
        g_variant_new("(ii@as)", 0, -1, g_variant_new_strv(NULL, 0)), NULL, 0, 2000, NULL, NULL);
    int act = 0;
    if (r) {
        GVariant *l = g_variant_get_child_value(r, 1);
        print_layout(l, 0);
        act = first_action(l);
        g_variant_unref(l);
        g_variant_unref(r);
    } else printf("no menu\n");
    fflush(stdout);
    g_dbus_connection_call_sync(bus, who, path, "org.kde.StatusNotifierItem", "Activate", g_variant_new("(ii)", 0, 0), NULL, 0, 2000, NULL, NULL);
    if (act)
        g_dbus_connection_call_sync(bus, who, menu, "com.canonical.dbusmenu", "Event",
            g_variant_new("(isvu)", act, "clicked", g_variant_new_int32(0), 0), NULL, 0, 2000, NULL, NULL);
    if (v) g_variant_unref(v);
    return G_SOURCE_REMOVE;
}
static void call(GDBusConnection *c, const gchar *snd, const gchar *path, const gchar *ifc, const gchar *m, GVariant *args,
                 GDBusMethodInvocation *inv, gpointer p) {
    (void)c; (void)path; (void)p;
    if (!strcmp(ifc, "org.kde.StatusNotifierWatcher") && !strcmp(m, "RegisterStatusNotifierItem")) {
        const gchar *item;
        g_variant_get(args, "(&s)", &item);
        static char *wp[2];
        g_free(wp[0]);
        g_free(wp[1]);
        wp[0] = g_strdup(snd);
        wp[1] = g_strdup(item[0] == '/' ? item : "/StatusNotifierItem");
        printf("registered %s\n", item[0] == '/' ? "a path" : item);
        fflush(stdout);
        g_dbus_method_invocation_return_value(inv, NULL);
        g_timeout_add(300, inspect, wp);
    } else if (!strcmp(m, "Notify")) {
        const gchar *app, *icon, *summary, *body;
        guint32 rep;
        g_variant_get(args, "(&su&s&s&s@as@a{sv}i)", &app, &rep, &icon, &summary, &body, NULL, NULL, NULL);
        printf("notification %s: %s\n", summary, body);
        fflush(stdout);
        g_dbus_method_invocation_return_value(inv, g_variant_new("(u)", 1));
    } else if (!strcmp(m, "GetCapabilities")) {
        const gchar *caps[] = { "body", NULL };
        g_dbus_method_invocation_return_value(inv, g_variant_new("(^as)", caps));
    } else g_dbus_method_invocation_return_value(inv, NULL);
}
static const char xml[] =
    "<node><interface name='org.kde.StatusNotifierWatcher'>"
    "<method name='RegisterStatusNotifierItem'><arg type='s' direction='in'/></method>"
    "<method name='RegisterStatusNotifierHost'><arg type='s' direction='in'/></method></interface>"
    "<interface name='org.freedesktop.Notifications'>"
    "<method name='Notify'><arg type='s' direction='in'/><arg type='u' direction='in'/><arg type='s' direction='in'/>"
    "<arg type='s' direction='in'/><arg type='s' direction='in'/><arg type='as' direction='in'/>"
    "<arg type='a{sv}' direction='in'/><arg type='i' direction='in'/><arg type='u' direction='out'/></method>"
    "<method name='GetCapabilities'><arg type='as' direction='out'/></method></interface></node>";

int main(void) {
    bus = g_bus_get_sync(G_BUS_TYPE_SESSION, NULL, NULL);
    if (!bus) return 1;
    GDBusNodeInfo *ni = g_dbus_node_info_new_for_xml(xml, NULL);
    static const GDBusInterfaceVTable vt = { call, NULL, NULL, { 0 } };
    g_dbus_connection_register_object(bus, "/StatusNotifierWatcher", ni->interfaces[0], &vt, NULL, NULL, NULL);
    g_dbus_connection_register_object(bus, "/org/freedesktop/Notifications", ni->interfaces[1], &vt, NULL, NULL, NULL);
    g_bus_own_name_on_connection(bus, "org.kde.StatusNotifierWatcher", 0, NULL, NULL, NULL, NULL);
    g_bus_own_name_on_connection(bus, "org.freedesktop.Notifications", 0, NULL, NULL, NULL, NULL);
    printf("watching\n");
    fflush(stdout);
    loop = g_main_loop_new(NULL, FALSE);
    g_main_loop_run(loop);
    return 0;
}
