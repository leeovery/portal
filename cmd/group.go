package cmd

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/leeovery/portal/internal/printable"
	"github.com/leeovery/portal/internal/project"
	"github.com/leeovery/portal/internal/resolver"
	"github.com/spf13/cobra"
)

var groupCmd = &cobra.Command{
	Use:   "group",
	Short: "Put projects in groups",
}

// The list is a machine interface: a line's first column says what it is, and
// its second the group, empty for a project in none. A new column goes last,
// and there is never a header or footer line.
var groupListCmd = &cobra.Command{
	Use:   "list",
	Short: "List every group with its folders, and every project with its group",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		store, err := loadProjectStore()
		if err != nil {
			return err
		}
		catalog, err := store.Load()
		if err != nil {
			return err
		}
		_, err = fmt.Fprint(cmd.OutOrStdout(), groupLines(catalog))
		return err
	},
}

func groupLines(c project.Catalog) string {
	var out strings.Builder
	line := func(columns ...string) { out.WriteString(tabbed(columns...)) }
	for _, g := range c.Groups {
		line("group", g.Name)
		for _, folder := range g.Folders {
			line("folder", g.Name, folder)
		}
	}
	key := c.Keys()
	idx := project.NewIndexBy(c, key)
	for _, p := range project.OnePerFolder(c.Projects, key) {
		line("project", idx.Group(p.Path), p.Name, p.Path)
	}
	return out.String()
}

// tabbed is one line for a program to read, its columns tab-separated. What would
// break the line or its columns, or act on a terminal, is blanked.
func tabbed(columns ...string) string {
	blanked := make([]string, len(columns))
	for i, column := range columns {
		blanked[i] = printable.Blanked(column)
	}
	return strings.Join(blanked, "\t") + "\n"
}

var groupLinkCmd = &cobra.Command{
	Use:   "link <group> <folder>",
	Short: "Put every project under a folder in a group, making the group if it's new",
	Args:  namedArgs(2),
	RunE: func(cmd *cobra.Command, args []string) error {
		folder, err := resolver.ResolvePath(args[1])
		if err != nil {
			return err
		}
		return changeGroup(cmd, func(store followedProjects) (string, error) {
			done, err := store.LinkFolder(args[0], folder, "cli")
			return saidJoining(shownPath(folder), "linked to", done), err
		})
	},
}

var groupUnlinkCmd = &cobra.Command{
	Use:   "unlink <folder>",
	Short: "Unlink a folder from its group",
	Args:  namedArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		// One gone from disk keeps its link, so is unlinked like any other.
		folder := resolver.NormalisePath(args[0])
		return changeGroup(cmd, func(store followedProjects) (string, error) {
			done, err := store.UnlinkFolder(folder, "cli")
			return fmt.Sprintf("%s is linked to no group now; %s has %s", shownPath(folder), done.Group, projectCount(done.Projects)), err
		})
	},
}

var groupAddCmd = &cobra.Command{
	Use:   "add <group> <project>",
	Short: "Put one project in a group, whatever its folder's, making the group if it's new",
	Long:  "Put one project in a group, whatever its folder's, making the group if it's new.\nThe project goes by its name or its path.",
	Args:  namedArgs(2),
	RunE: func(cmd *cobra.Command, args []string) error {
		return changeGroup(cmd, func(store followedProjects) (string, error) {
			p, err := namedProject(store, args[1])
			if err != nil {
				return "", err
			}
			done, err := store.SetGroup(p.Path, args[0], "cli")
			return saidJoining(p.Name, "in", done), err
		})
	},
}

var groupRemoveCmd = &cobra.Command{
	Use:   "remove <project>",
	Short: "Clear a project's own group, leaving it in its folder's, if any",
	Args:  namedArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		return changeGroup(cmd, func(store followedProjects) (string, error) {
			p, err := namedProject(store, args[0])
			if err != nil {
				return "", err
			}
			done, err := store.ClearGroup(p.Path, "cli")
			if done.Now != "" {
				return fmt.Sprintf("%s is in %s now, by its folder", p.Name, done.Now), err
			}
			return fmt.Sprintf("%s is in no group now", p.Name), err
		})
	},
}

var groupRenameCmd = &cobra.Command{
	Use:   "rename <group> <name>",
	Short: "Rename a group",
	Args:  namedArgs(2),
	RunE: func(cmd *cobra.Command, args []string) error {
		return changeGroup(cmd, func(store followedProjects) (string, error) {
			done, err := store.RenameGroup(args[0], args[1], "cli")
			if !done.Changed {
				return done.Group + " is called that already", err
			}
			return fmt.Sprintf("%s is called %s now", done.Was, done.Group), err
		})
	},
}

var groupDeleteCmd = &cobra.Command{
	Use:   "delete <group>",
	Short: "Delete a group, leaving its projects",
	Args:  namedArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		return changeGroup(cmd, func(store followedProjects) (string, error) {
			done, err := store.DeleteGroup(args[0], "cli")
			if done.Projects == 0 {
				return done.Group + " is deleted, and had no projects", err
			}
			return fmt.Sprintf("%s is deleted, and its %s stayed", done.Group, projectCount(done.Projects)), err
		})
	},
}

// changeGroup makes one change to the groups and prints the line change says
// of it, or nothing should it fail.
func changeGroup(cmd *cobra.Command, change func(followedProjects) (said string, err error)) error {
	store, err := loadFollowedProjects(cmd.Context())
	if err != nil {
		return err
	}
	said, err := change(store)
	if errors.Is(err, project.ErrGroupName) {
		return NewUsageError(err.Error())
	}
	if err != nil {
		return err
	}
	_, err = fmt.Fprintln(cmd.OutOrStdout(), said)
	return err
}

// saidJoining is the line for what, a folder or a project, having joined a
// group, how being the word between them.
func saidJoining(what, how string, done project.GroupChange) string {
	if !done.Changed {
		return fmt.Sprintf("%s is %s %s already", what, how, done.Group)
	}
	if done.Made {
		return fmt.Sprintf("%s is new, with %s", done.Group, projectCount(done.Projects))
	}
	return fmt.Sprintf("%s is %s %s now, which has %s", what, how, done.Group, projectCount(done.Projects))
}

func projectCount(n int) string { return pluralCount(n, "project", "projects") }

func shownPath(path string) string {
	return resolver.AbbreviateHome(resolver.ProcessHome(), path)
}

// namedArgs takes n arguments, none of them blank. A script whose variable is
// unset passes an empty one, which as a path would be the directory it runs in.
func namedArgs(n int) cobra.PositionalArgs {
	return func(cmd *cobra.Command, args []string) error {
		if err := cobra.ExactArgs(n)(cmd, args); err != nil {
			return err
		}
		for i, arg := range args {
			if strings.TrimSpace(arg) == "" {
				return fmt.Errorf("%s is empty", strings.Fields(cmd.Use)[1+i])
			}
		}
		return nil
	}
}

// namedProject is the saved project arg names, by its name in any case, else by
// its path. A name projects in several folders share picks none of them; one
// folder saved under several spellings is one project.
func namedProject(store followedProjects, arg string) (project.Project, error) {
	named, err := projectsNamed(store, arg)
	if err != nil {
		return project.Project{}, err
	}
	switch len(named) {
	case 0:
		return project.Project{}, fmt.Errorf("no project is called %q, or saved at that path", arg)
	case 1:
		return named[0], nil
	}
	var paths []string
	for _, p := range named {
		paths = append(paths, shownPath(p.Path))
	}
	return project.Project{}, fmt.Errorf("%d projects are called %s: give the path of one, %s", len(named), named[0].Name, strings.Join(paths, " or "))
}

// projectsNamed is the projects arg names, one to a folder. A name is of a project as it
// is stored, and a path of the folder that is there now.
func projectsNamed(store followedProjects, arg string) ([]project.Project, error) {
	c, err := store.Load()
	if err != nil {
		return nil, err
	}
	if named := projectsWhere(c, func(p project.Project) bool { return strings.EqualFold(p.Name, arg) }); len(named) > 0 {
		return project.OnePerFolder(named, c.Keys()), nil
	}
	path := store.meant(resolver.NormalisePath(arg))
	if c, err = store.Load(); err != nil {
		return nil, err
	}
	if at := projectsWhere(c, func(p project.Project) bool { return p.Path == path }); len(at) > 0 {
		return at, nil
	}
	key := c.Keys(path)
	return project.OnePerFolder(projectsWhere(c, func(p project.Project) bool { return key(p.Path) == key(path) }), key), nil
}

func projectsWhere(c project.Catalog, wanted func(project.Project) bool) []project.Project {
	return slices.DeleteFunc(slices.Clone(c.Projects), func(p project.Project) bool { return !wanted(p) })
}

func init() {
	groupCmd.AddCommand(groupListCmd, groupLinkCmd, groupUnlinkCmd, groupAddCmd, groupRemoveCmd, groupRenameCmd, groupDeleteCmd)
	rootCmd.AddCommand(groupCmd)
}
